package pos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/sales"
)

// Offline synchronization - the upload side (Phase 14).
//
// A till keeps every sale it could not post in a local outbox and uploads
// them in batches to POST /pos/sync/upload. Each item is acknowledged on its
// own: accepted (recorded now), duplicate (recorded before - the idempotency
// key matched), refused (the server will refuse it every time: parked on
// the till and copied to the dead-letter queue here) or retry (a temporary
// server problem: the till backs off and tries again).

// maxUploadBatch bounds one upload request.
const maxUploadBatch = 50

// permOfflineSupervisor is what an offline supervisor PIN stands in for -
// the same permission an online grant is minted for.
const permOfflineSupervisor = "pos.discount.override"

// Ack statuses for one uploaded sale.
const (
	AckAccepted  = "accepted"
	AckDuplicate = "duplicate"
	AckRefused   = "refused"
	AckRetry     = "retry"
)

// UploadAck acknowledges one sale of a batch upload.
type UploadAck struct {
	Key       string   `json:"key"`
	Status    string   `json:"status"`
	SaleID    string   `json:"sale_id,omitempty"`
	ReceiptNo uint64   `json:"receipt_no,omitempty"`
	Code      string   `json:"code,omitempty"`
	Message   string   `json:"message,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// RecordSale records one sale from a terminal (online checkout or offline
// upload). The idempotency key is checked first, so a sale that reached the
// server once always deduplicates - even when the cashier's permissions or
// the supervisor grant it carried have changed or expired since.
func (s *Service) RecordSale(ctx context.Context, d Device, req SaleRequest) (sales.SaleDetail, bool, error) {
	if s.sales == nil {
		return sales.SaleDetail{}, false, httpx.ErrNotFound
	}
	if req.IdempotencyKey != "" {
		dup, err := s.sales.FindByIdempotencyKey(ctx, d.TenantID, req.IdempotencyKey)
		if err != nil {
			return sales.SaleDetail{}, false, err
		}
		if dup != nil {
			return *dup, true, nil
		}
	}
	// The cashier must hold pos.sale.create - the PIN session is not the
	// security boundary for uploads.
	cashierID, err := s.userByPublicID(ctx, d.TenantID, req.CashierID)
	if err != nil {
		return sales.SaleDetail{}, false, sales.ErrCashierNotFound
	}
	authz, err := s.sales.Authz(ctx, d.TenantID, cashierID)
	if err != nil {
		return sales.SaleDetail{}, false, sales.ErrCashierNotFound
	}
	if !authz.Perms["pos.sale.create"] {
		return sales.SaleDetail{}, false, httpx.ErrForbidden
	}
	soldAt, err := time.Parse(time.RFC3339, req.SoldAt)
	if err != nil {
		soldAt = time.Now()
	}
	supervisorID, conflicts, err := s.resolveSupervisor(ctx, d, req)
	if err != nil {
		return sales.SaleDetail{}, false, err
	}
	termID := d.TerminalID
	return s.sales.Complete(ctx, sales.CompleteInput{
		TenantID: d.TenantID, BranchID: d.BranchID, TerminalID: &termID,
		CashierID: &cashierID, CustomerID: req.CustomerID,
		IdempotencyKey: req.IdempotencyKey, Source: sales.SourcePOS, SoldAt: soldAt,
		Lines: req.Lines, OrderDiscount: req.OrderDiscount, Payments: req.Payments,
		ActorID: cashierID, ActorType: "user", SupervisorID: supervisorID,
		DiscountNote: req.DiscountNote, Offline: req.Offline,
		TillLines: req.TillLines, Conflicts: conflicts,
		BuyerPIN: req.BuyerPIN, BuyerName: req.BuyerName,
		AgeVerified: req.AgeVerified,
	})
}

// resolveSupervisor turns the sale's supervisor evidence into the
// authorizing user. Online, only a live server grant counts. Offline, a
// grant that has since expired is not the cashier's fault: the supervisor
// whose PIN the till checked is accepted if they still hold the permission,
// and the sale is flagged for review.
func (s *Service) resolveSupervisor(ctx context.Context, d Device, req SaleRequest) (*uint64, []sales.Conflict, error) {
	id, err := s.ConsumeGrant(d, req.SupervisorGrant, permOfflineSupervisor)
	if !req.Offline {
		return id, nil, err
	}
	if err == nil && id != nil {
		return id, nil, nil
	}
	if req.SupervisorID == "" {
		return nil, nil, nil // the sale must stand on the cashier's own limits
	}
	uid, uerr := s.userByPublicID(ctx, d.TenantID, req.SupervisorID)
	if uerr != nil {
		return nil, nil, nil
	}
	a, aerr := s.sales.Authz(ctx, d.TenantID, uid)
	if aerr != nil || !a.Perms[permOfflineSupervisor] {
		return nil, nil, nil
	}
	var name string
	_ = s.conn.GetContext(ctx, &name, `SELECT name FROM users WHERE id = ?`, uid)
	return &uid, []sales.Conflict{{
		Kind:    sales.ConflictOfflineAuth,
		Summary: fmt.Sprintf("%s authorised this sale with a PIN checked offline at the till", name),
		Details: map[string]any{"supervisor": name, "note": req.DiscountNote},
	}}, nil
}

// Upload records a batch of outbox sales, acknowledging each one.
func (s *Service) Upload(ctx context.Context, d Device, items []json.RawMessage) []UploadAck {
	acks := make([]UploadAck, 0, len(items))
	for _, raw := range items {
		acks = append(acks, s.uploadOne(ctx, d, raw))
	}
	_ = s.repo.TouchUpload(ctx, d.TerminalID)
	return acks
}

func (s *Service) uploadOne(ctx context.Context, d Device, raw json.RawMessage) UploadAck {
	var req SaleRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return UploadAck{Status: AckRefused, Code: "bad_request", Message: "Malformed sale: " + err.Error()}
	}
	ack := UploadAck{Key: req.IdempotencyKey}
	if req.IdempotencyKey == "" {
		ack.Status, ack.Code, ack.Message = AckRefused, "idempotency_key_required",
			"An outbox sale needs its idempotency key."
		return ack
	}
	detail, deduped, err := s.RecordSale(ctx, d, req)
	if err != nil {
		refused, code, msg := classifyUploadError(err)
		ack.Code, ack.Message = code, msg
		if !refused {
			ack.Status = AckRetry
			slog.Default().Error("pos: upload sale", "key", req.IdempotencyKey, "err", err)
			return ack
		}
		ack.Status = AckRefused
		if derr := s.repo.UpsertDeadLetter(ctx, d, security.NewPublicID(), req.IdempotencyKey,
			string(raw), code, msg); derr != nil {
			slog.Default().Error("pos: store dead letter", "key", req.IdempotencyKey, "err", derr)
		}
		return ack
	}
	ack.Status = AckAccepted
	if deduped {
		ack.Status = AckDuplicate
	}
	ack.SaleID, ack.ReceiptNo = detail.Sale.PublicID, detail.Sale.ReceiptNo
	ack.Conflicts = conflictKinds(detail.Conflicts)
	s.resolveDeadLetter(ctx, d, req.IdempotencyKey, detail.Sale.ID)
	s.fiscalize(ctx, d, detail.Sale.ID, 0) // queued; the worker sends uploads in order
	if !deduped {
		var cashierID uint64
		if detail.Sale.CashierID != nil {
			cashierID = *detail.Sale.CashierID
		}
		s.issueReceipt(ctx, d, detail, cashierID) // the real receipt for the provisional one
	}
	return ack
}

// resolveDeadLetter closes a dead letter once its sale is recorded.
func (s *Service) resolveDeadLetter(ctx context.Context, d Device, key string, saleID uint64) {
	if key == "" || saleID == 0 {
		return
	}
	if err := s.repo.ResolveDeadLetter(ctx, d.TenantID, key, saleID); err != nil {
		slog.Default().Warn("pos: resolve dead letter", "key", key, "err", err)
	}
}

// ReplayDeadLetter re-submits a refused upload from the back office, as the
// terminal that sent it, after the cause was fixed (a product re-activated,
// a cashier re-enabled...). It returns the outcome like an upload ack.
func (s *Service) ReplayDeadLetter(ctx context.Context, tenantID uint64, publicID string) (UploadAck, error) {
	row, err := s.repo.DeadLetter(ctx, tenantID, publicID)
	if err != nil {
		return UploadAck{}, httpx.ErrNotFound
	}
	if row.Status != "open" {
		return UploadAck{}, httpx.NewError(409, "not_open", "Only an open dead letter can be retried.")
	}
	d := Device{TenantID: row.TenantID, BranchID: row.BranchID, TerminalID: row.TerminalID}
	return s.uploadOne(ctx, d, json.RawMessage(row.Payload)), nil
}

// classifyUploadError tells a permanent refusal (the same body will be
// refused every time) from a temporary failure worth retrying.
func classifyUploadError(err error) (refused bool, code, msg string) {
	var he *httpx.Error
	if !errors.As(err, &he) {
		return false, "server_error", "The server could not record the sale right now."
	}
	msg = he.Message
	if len(he.Details) > 0 {
		if raw, jerr := json.Marshal(he.Details); jerr == nil {
			msg += " " + string(raw)
		}
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	switch {
	case he.Status == http.StatusUnauthorized, he.Status == http.StatusRequestTimeout,
		he.Status == http.StatusTooManyRequests, he.Status >= 500:
		return false, he.Code, msg
	}
	return he.Status >= 400, he.Code, msg
}

func conflictKinds(cs []sales.Conflict) []string {
	if len(cs) == 0 {
		return nil
	}
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Kind)
	}
	return out
}

// UploadRequest is POST /pos/sync/upload.
type UploadRequest struct {
	Sales []json.RawMessage `json:"sales"`
}

// Upload handles POST /pos/sync/upload - a batch of outbox sales.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	d, _ := DeviceFrom(r.Context())
	var req UploadRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Sales) == 0 || len(req.Sales) > maxUploadBatch {
		httpx.WriteError(w, r, httpx.ErrValidation.WithDetails(map[string]any{
			"sales": fmt.Sprintf("send between 1 and %d sales", maxUploadBatch)}))
		return
	}
	httpx.OK(w, map[string]any{"results": h.svc.Upload(r.Context(), d, req.Sales)})
}

// SyncReport is the outbox state a till reports with its heartbeat.
type SyncReport struct {
	Pending         int    `json:"pending"`
	Failed          int    `json:"failed"`
	OldestPendingAt string `json:"oldest_pending_at"`
	CatalogSyncedAt string `json:"catalog_synced_at"`
	LastUploadAt    string `json:"last_upload_at"`
	LastError       string `json:"last_error"`
	Version         string `json:"version"`
	// Channel is the till's update channel (stable | beta).
	Channel string `json:"channel,omitempty"`
}

// Heartbeat handles POST /pos/heartbeat - the device-auth middleware already
// refreshed last_seen. A till may send its outbox state (SyncReport) as the
// body so the back office can see sales waiting to upload; older tills send
// no body. Returns server time for the status bar.
func (h *Handler) Heartbeat(w http.ResponseWriter, r *http.Request) {
	d, _ := DeviceFrom(r.Context())
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	out := map[string]any{"server_time": time.Now().UTC().Format(time.RFC3339)}
	if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		var rep SyncReport
		if json.Unmarshal(raw, &rep) == nil {
			if err := h.svc.repo.ReportSync(r.Context(), d.TerminalID, rep); err != nil {
				slog.Default().Warn("pos: store sync report", "terminal", d.TerminalID, "err", err)
			}
			if up := h.svc.updateFor(r.Context(), rep.Version, rep.Channel); up != nil {
				out["update"] = up
			}
		}
	}
	httpx.OK(w, out)
}
