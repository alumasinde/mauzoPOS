package notifications

import (
	"context"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/identity"
)

// ExpiryWindowDays is how far ahead expiring batches surface in the feed.
const ExpiryWindowDays = 14

// Service builds the per-user feed.
type Service struct {
	repo *Repo
}

// NewService wires the service. conn is accepted for parity with other
// module services (the feed is repo-only for now).
func NewService(conn *sqlx.DB, repo *Repo) *Service {
	_ = conn
	return &Service{repo: repo}
}

// sourcePerms maps each feed source to the permission that may see it. The
// keys double as the source name; an actor only gets sources they can act on.
var sourcePerms = map[string]string{
	"low_stock":  "inventory.stock.view",
	"expiry":     "inventory.stock.view",
	"mpesa":      "mpesa.transaction.view",
	"shifts":     "shifts.variance.approve",
	"purchasing": "purchasing.supplier.view",
}

// Feed returns the actor's notifications, newest/severe first, with read state.
func (s *Service) Feed(ctx context.Context, actor identity.Actor) ([]Notification, int, error) {
	var branchIDs []uint64
	if !actor.Access.AllBranches {
		branchIDs = actor.Access.Branches
	}
	var out []Notification
	seen := map[string]bool{}
	add := func(rows []Notification, err error) error {
		if err != nil {
			return err
		}
		for _, n := range rows {
			if !seen[n.Key] {
				seen[n.Key] = true
				out = append(out, n)
			}
		}
		return nil
	}
	if actor.Can(sourcePerms["low_stock"]) {
		if err := add(s.repo.LowStock(ctx, actor.TenantID, branchIDs)); err != nil {
			return nil, 0, err
		}
		if err := add(s.repo.Expiring(ctx, actor.TenantID, branchIDs, ExpiryWindowDays)); err != nil {
			return nil, 0, err
		}
	}
	if actor.Can(sourcePerms["mpesa"]) {
		if err := add(s.repo.MpesaUnallocated(ctx, actor.TenantID, branchIDs)); err != nil {
			return nil, 0, err
		}
	}
	if actor.Can(sourcePerms["shifts"]) {
		if err := add(s.repo.PendingVariances(ctx, actor.TenantID, branchIDs)); err != nil {
			return nil, 0, err
		}
	}
	if actor.Can(sourcePerms["purchasing"]) {
		if err := add(s.repo.OverdueInvoices(ctx, actor.TenantID)); err != nil {
			return nil, 0, err
		}
	}
	dismissed, err := s.repo.Dismissed(ctx, actor.TenantID, actor.ID)
	if err != nil {
		return nil, 0, err
	}
	unread := 0
	for i := range out {
		out[i].Read = dismissed[out[i].Key]
		if !out[i].Read {
			unread++
		}
		if out[i].At.IsZero() {
			out[i].At = time.Now()
		}
	}
	sevRank := map[string]int{SevDanger: 0, SevWarn: 1, SevInfo: 2}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Read != out[j].Read {
			return !out[i].Read
		}
		return sevRank[out[i].Severity] < sevRank[out[j].Severity]
	})
	return out, unread, nil
}

// MarkRead dismisses the given keys for the user.
func (s *Service) MarkRead(ctx context.Context, actor identity.Actor, keys []string) error {
	return s.repo.Dismiss(ctx, actor.TenantID, actor.ID, keys)
}
