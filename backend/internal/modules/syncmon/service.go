package syncmon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"mauzo/internal/core/httpx"
)

// Replayer re-submits a refused upload as the terminal that sent it (the pos
// module fills it; declared here so syncmon never imports pos).
type Replayer interface {
	ReplayDeadLetter(ctx context.Context, tenantID uint64, publicID string) (ReplayResult, error)
}

// ReplayResult is the outcome of a back-office retry.
type ReplayResult struct {
	Status    string   `json:"status"` // accepted | duplicate | refused | retry
	SaleID    string   `json:"sale_id,omitempty"`
	ReceiptNo uint64   `json:"receipt_no,omitempty"`
	Code      string   `json:"code,omitempty"`
	Message   string   `json:"message,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// Service is the sync monitoring surface.
type Service struct {
	repo   *Repo
	replay Replayer
	now    func() time.Time
}

// NewService builds a Service.
func NewService(repo *Repo) *Service { return &Service{repo: repo, now: time.Now} }

// BindReplayer attaches the pos replay surface (wired after construction).
func (s *Service) BindReplayer(r Replayer) { s.replay = r }

// Errors.
var (
	ErrConflictNotFound = httpx.NewError(404, "not_found", "That conflict does not exist or is already resolved.")
	ErrDeadNotFound     = httpx.NewError(404, "not_found", "That refused upload does not exist or is no longer open.")
	ErrNoteRequired     = httpx.NewError(422, "note_required", "Add a short note saying how this was handled.")
)

// Overview returns every terminal's sync health plus totals.
func (s *Service) Overview(ctx context.Context, tenantID uint64, branchIDs []uint64) (Overview, error) {
	items, err := s.repo.Terminals(ctx, tenantID, branchIDs)
	if err != nil {
		return Overview{}, err
	}
	ov := Overview{Items: items}
	now := s.now().UTC()
	for i := range ov.Items {
		t := &ov.Items[i]
		t.assess(now)
		ov.Terminals++
		if t.Online {
			ov.Online++
		}
		if t.Health == HealthAttention || t.Health == HealthBacklog {
			ov.NeedsAttention++
		}
		ov.PendingSales += t.Pending
		ov.FailedSales += t.Failed
	}
	if ov.OpenConflicts, err = s.repo.countOpen(ctx, "sync_conflicts", tenantID, branchIDs); err != nil {
		return ov, err
	}
	if ov.OpenDeadLetters, err = s.repo.countOpen(ctx, "sync_dead_letters", tenantID, branchIDs); err != nil {
		return ov, err
	}
	return ov, nil
}

// Conflicts pages conflicts with their details decoded.
func (s *Service) Conflicts(ctx context.Context, tenantID uint64, f ListFilter) ([]Conflict, int, error) {
	items, total, err := s.repo.Conflicts(ctx, tenantID, f)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		var v any
		if json.Unmarshal([]byte(items[i].Details), &v) == nil {
			items[i].DetailsJSON = v
		}
	}
	return items, total, nil
}

// ResolveConflict closes a conflict with the reviewer's note.
func (s *Service) ResolveConflict(ctx context.Context, tenantID uint64, branchIDs []uint64,
	publicID string, userID uint64, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return ErrNoteRequired
	}
	if len(note) > 255 {
		note = note[:255]
	}
	err := s.repo.ResolveConflict(ctx, tenantID, branchIDs, publicID, userID, note)
	if errors.Is(err, ErrNotFound) {
		return ErrConflictNotFound
	}
	return err
}

// DeadLetters pages refused uploads with a readable payload summary.
func (s *Service) DeadLetters(ctx context.Context, tenantID uint64, f ListFilter) ([]DeadLetter, int, error) {
	items, total, err := s.repo.DeadLetters(ctx, tenantID, f)
	if err != nil {
		return nil, 0, err
	}
	cashierIDs := []string{}
	type payload struct {
		CashierID     string            `json:"cashier_id"`
		SoldAt        string            `json:"sold_at"`
		OrderDiscount string            `json:"order_discount"`
		Offline       bool              `json:"offline"`
		Lines         []json.RawMessage `json:"lines"`
		Payments      []struct {
			Method string `json:"method"`
			Amount string `json:"amount"`
		} `json:"payments"`
	}
	parsed := make([]*payload, len(items))
	for i := range items {
		var p payload
		if json.Unmarshal([]byte(items[i].Payload), &p) != nil {
			continue
		}
		parsed[i] = &p
		if p.CashierID != "" {
			cashierIDs = append(cashierIDs, p.CashierID)
		}
	}
	names, err := s.repo.CashierNames(ctx, tenantID, cashierIDs)
	if err != nil {
		return nil, 0, err
	}
	for i, p := range parsed {
		if p == nil {
			continue
		}
		paid := decimal.Zero
		methods := []string{}
		for _, pay := range p.Payments {
			if amt, perr := decimal.NewFromString(pay.Amount); perr == nil {
				paid = paid.Add(amt)
			}
			methods = append(methods, pay.Method)
		}
		items[i].Sale = &PayloadSummary{
			SoldAt: p.SoldAt, Cashier: names[p.CashierID], Lines: len(p.Lines),
			Paid: paid.StringFixed(2), Methods: strings.Join(methods, ", "),
			Offline: p.Offline, Discount: p.OrderDiscount,
		}
	}
	return items, total, nil
}

// inScope checks a dead letter is visible to the actor.
func (s *Service) inScope(ctx context.Context, tenantID uint64, branchIDs []uint64, publicID string) error {
	branchID, status, err := s.repo.DeadLetterBranch(ctx, tenantID, publicID)
	if errors.Is(err, ErrNotFound) || status != "open" {
		return ErrDeadNotFound
	}
	if err != nil {
		return err
	}
	if branchIDs != nil {
		for _, id := range branchIDs {
			if id == branchID {
				return nil
			}
		}
		return ErrDeadNotFound
	}
	return nil
}

// RetryDeadLetter replays a refused upload now.
func (s *Service) RetryDeadLetter(ctx context.Context, tenantID uint64, branchIDs []uint64, publicID string) (ReplayResult, error) {
	if s.replay == nil {
		return ReplayResult{}, httpx.ErrNotFound
	}
	if err := s.inScope(ctx, tenantID, branchIDs, publicID); err != nil {
		return ReplayResult{}, err
	}
	return s.replay.ReplayDeadLetter(ctx, tenantID, publicID)
}

// DismissDeadLetter closes a refused upload without recording it.
func (s *Service) DismissDeadLetter(ctx context.Context, tenantID uint64, branchIDs []uint64,
	publicID string, userID uint64, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return ErrNoteRequired
	}
	if len(note) > 255 {
		note = note[:255]
	}
	if err := s.inScope(ctx, tenantID, branchIDs, publicID); err != nil {
		return err
	}
	err := s.repo.DismissDeadLetter(ctx, tenantID, publicID, userID, note)
	if errors.Is(err, ErrNotFound) {
		return ErrDeadNotFound
	}
	return err
}
