package bindings

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"mauzo/desktop/localdb"
)

// Outbox upload (Phase 14). Sales the till could not post wait in the local
// outbox and go up in batches to POST /pos/sync/upload; every sale is
// acknowledged on its own:
//
//	accepted / duplicate → marked uploaded (the server has it)
//	refused              → parked for a person; re-checked every 30 minutes
//	                       in case the back office replayed or fixed it
//	retry                → backs off (15 s doubling to 15 min, with jitter)
//
// A network failure stops the pass without counting against any sale.

const (
	uploadBatch    = 20         // sales per request
	uploadMaxBytes = 600 * 1024 // keep each request well under the API's 1 MiB body limit
	probeBatch     = 5          // refused sales re-checked per pass
)

// uploadAck mirrors pos.UploadAck.
type uploadAck struct {
	Key       string   `json:"key"`
	Status    string   `json:"status"`
	SaleID    string   `json:"sale_id"`
	ReceiptNo uint64   `json:"receipt_no"`
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	Conflicts []string `json:"conflicts"`
}

// SyncPending uploads due outbox sales (and re-checks a few refused ones).
// It returns how many reached the server in this pass. Safe to call from
// several timers: one pass runs at a time.
func (a *App) SyncPending() (int, error) {
	if a.db == nil {
		return 0, errors.New("local database not ready")
	}
	if a.token == "" {
		return 0, nil
	}
	a.pushMu.Lock()
	defer a.pushMu.Unlock()
	tenant := a.tenant()
	now := time.Now()
	due, err := a.db.DueSales(a.ctx, tenant, now, uploadBatch*5)
	if err != nil {
		return 0, err
	}
	probe, err := a.db.ProbeSales(a.ctx, tenant, now, probeBatch)
	if err != nil {
		return 0, err
	}
	rows := make([]localdb.PendingSale, 0, len(due)+len(probe))
	rows = append(rows, due...)
	rows = append(rows, probe...)
	if len(rows) == 0 {
		return 0, nil
	}
	uploaded := 0
	for _, chunk := range chunkSales(rows) {
		n, err := a.uploadChunk(chunk)
		uploaded += n
		if err != nil {
			return uploaded, err
		}
	}
	_ = a.db.PruneUploaded(a.ctx, now)
	return uploaded, nil
}

// chunkSales splits rows into requests of at most uploadBatch sales and
// uploadMaxBytes of payload (a single oversized sale still goes alone).
func chunkSales(rows []localdb.PendingSale) [][]localdb.PendingSale {
	var out [][]localdb.PendingSale
	var cur []localdb.PendingSale
	size := 0
	for _, r := range rows {
		if len(cur) > 0 && (len(cur) >= uploadBatch || size+len(r.Payload) > uploadMaxBytes) {
			out = append(out, cur)
			cur, size = nil, 0
		}
		cur = append(cur, r)
		size += len(r.Payload)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// uploadChunk sends one batch and applies the acknowledgements.
func (a *App) uploadChunk(rows []localdb.PendingSale) (int, error) {
	items := make([]json.RawMessage, len(rows))
	for i, r := range rows {
		items[i] = json.RawMessage(r.Payload)
	}
	var out struct {
		Results []uploadAck `json:"results"`
	}
	err := a.requestLong("POST", "/api/v1/pos/sync/upload", map[string]any{"sales": items}, &out)
	if errors.Is(err, ErrOffline) {
		return 0, err // nobody's fault: try again next pass, no attempt counted
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) && (apiErr.status == http.StatusNotFound || apiErr.status == http.StatusMethodNotAllowed) {
		return a.uploadOneByOne(rows) // a server older than the batch endpoint
	}
	now := time.Now()
	if err == nil && len(out.Results) != len(rows) {
		err = errors.New("the server acknowledged a different number of sales")
	}
	if err != nil {
		for _, r := range rows {
			a.retryOrProbe(r, err.Error(), now)
		}
		_ = a.db.SetMeta(a.ctx, "last_upload_error", err.Error())
		return 0, err
	}
	uploaded := 0
	for i, ack := range out.Results {
		r := rows[i]
		switch ack.Status {
		case "accepted", "duplicate":
			if err := a.db.MarkSaleUploaded(a.ctx, r.ID, ack.SaleID, ack.ReceiptNo, ack.Conflicts); err != nil {
				return uploaded, err
			}
			uploaded++
		case "refused":
			reason := ack.Message
			if reason == "" {
				reason = ack.Code
			}
			if r.Status == localdb.PendingFailed {
				_ = a.db.MarkSaleProbed(a.ctx, r.ID, reason, now)
			} else if err := a.db.MarkSaleFailed(a.ctx, r.ID, reason); err != nil {
				return uploaded, err
			}
		default: // retry, or anything this version does not know
			a.retryOrProbe(r, ack.Message, now)
		}
	}
	if uploaded > 0 {
		_ = a.db.SetMeta(a.ctx, "last_upload_at", now.UTC().Format(time.RFC3339))
	}
	_ = a.db.SetMeta(a.ctx, "last_upload_error", "")
	return uploaded, nil
}

// retryOrProbe schedules a queued sale's next attempt; a refused sale that
// was only being re-checked just records the check.
func (a *App) retryOrProbe(r localdb.PendingSale, reason string, now time.Time) {
	if r.Status == localdb.PendingFailed {
		_ = a.db.MarkSaleProbed(a.ctx, r.ID, r.LastError, now)
		return
	}
	_ = a.db.MarkSaleRetry(a.ctx, r.ID, reason, now)
}

// uploadOneByOne is the pre-batch path: POST /pos/sales per sale.
func (a *App) uploadOneByOne(rows []localdb.PendingSale) (int, error) {
	uploaded := 0
	now := time.Now()
	for _, r := range rows {
		var res saleResponse
		err := a.request("POST", "/api/v1/pos/sales", json.RawMessage(r.Payload), &res)
		if errors.Is(err, ErrOffline) {
			return uploaded, err
		}
		var apiErr *apiError
		switch {
		case err == nil:
			if merr := a.db.MarkSaleUploaded(a.ctx, r.ID, res.Sale.ID, res.ReceiptNo, nil); merr != nil {
				return uploaded, merr
			}
			uploaded++
		case errors.As(err, &apiErr) && apiErr.refused():
			if r.Status == localdb.PendingFailed {
				_ = a.db.MarkSaleProbed(a.ctx, r.ID, apiErr.Error(), now)
			} else if merr := a.db.MarkSaleFailed(a.ctx, r.ID, apiErr.Error()); merr != nil {
				return uploaded, merr
			}
		default:
			a.retryOrProbe(r, err.Error(), now)
		}
	}
	return uploaded, nil
}

// FailedSales lists offline sales the server refused (needs attention).
func (a *App) FailedSales() ([]localdb.FailedSale, error) {
	if a.db == nil {
		return nil, errors.New("local database not ready")
	}
	return a.db.FailedSales(a.ctx, a.tenant())
}

// RetryFailedSale queues a refused sale again and tries to upload it now.
func (a *App) RetryFailedSale(id string) (int, error) {
	if a.db == nil {
		return 0, errors.New("local database not ready")
	}
	if err := a.db.RequeueSale(a.ctx, id); err != nil {
		return 0, err
	}
	return a.SyncPending()
}

// tenant is the business this till is paired with (outbox rows are tagged).
func (a *App) tenant() string {
	if a.db == nil {
		return ""
	}
	t, _ := a.db.Meta(a.ctx, "tenant_slug")
	return t
}
