package pos

import (
	"context"
	"time"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/security"
)

// Supervisor grants are the proof that a sensitive action was authorized on
// this terminal: /pos/authorize mints a single-use token bound to the device,
// the authorizing user and the permission; the action endpoint consumes it.
// Like PIN lockout they live in memory — a restart simply requires
// re-authorization.
const grantTTL = 2 * time.Minute

// saleGrantTTL is the life of a grant that approves a sale's discount or
// price: the supervisor approves when the discount is given, and the sale
// may be paid a while later (an M-Pesa prompt, a customer fetching cash).
const saleGrantTTL = 30 * time.Minute

// ttlFor returns how long a grant for perm stays valid.
func ttlFor(perm string) time.Duration {
	if perm == PermDiscountOverride || perm == PermPriceOverride {
		return saleGrantTTL
	}
	return grantTTL
}

type grant struct {
	tenantID   uint64 // grants are bound to the device that minted them
	userID     uint64
	permission string
	expires    time.Time
}

// ErrGrantInvalid rejects a missing/expired/wrong-permission grant.
var ErrGrantInvalid = httpx.NewError(403, "grant_invalid",
	"That supervisor authorization is missing or expired.")

// AuthorizeResult is /pos/authorize output: the supervisor's name plus a
// one-time grant token for the action that needed approval.
type AuthorizeResult struct {
	Name  string `json:"name"`
	Grant string `json:"grant"`
	// SupervisorID is the authorizing user's public id. The till keeps it
	// with a sale it then has to queue offline, so the upload can still be
	// attributed after the in-memory grant expired.
	SupervisorID string `json:"supervisor_id"`
}

// Authorize verifies a supervisor PIN for perm and mints a grant token.
func (s *Service) Authorize(ctx context.Context, d Device, perm, pin string) (AuthorizeResult, error) {
	users, err := s.repo.UsersWithPermission(ctx, d.TenantID, perm)
	if err != nil {
		return AuthorizeResult{}, err
	}
	for _, u := range users {
		if s.locked(u.ID) {
			continue
		}
		hash, _, _, err := s.repo.UserPIN(ctx, d.TenantID, u.ID)
		if err != nil {
			continue
		}
		if security.VerifyPassword(pin, hash) == nil {
			s.clearFail(u.ID)
			tok, err := security.NewToken()
			if err != nil {
				return AuthorizeResult{}, err
			}
			now := time.Now()
			s.mu.Lock()
			for k, g := range s.grants { // unused grants (a cancelled cart) expire here
				if now.After(g.expires) {
					delete(s.grants, k)
				}
			}
			s.grants[tok] = grant{tenantID: d.TenantID, userID: u.ID, permission: perm, expires: now.Add(ttlFor(perm))}
			s.mu.Unlock()
			return AuthorizeResult{Name: u.Name, Grant: tok, SupervisorID: u.PublicID}, nil
		}
		s.recordFail(u.ID)
	}
	return AuthorizeResult{}, ErrBadPIN
}

// ConsumeGrant validates a grant token for perm and returns the authorizing
// user id. Single-use: a grant is deleted on read.
func (s *Service) ConsumeGrant(d Device, token, perm string) (*uint64, error) {
	if token == "" {
		return nil, nil
	}
	s.mu.Lock()
	g, ok := s.grants[token]
	delete(s.grants, token)
	s.mu.Unlock()
	if !ok || time.Now().After(g.expires) || g.permission != perm || g.tenantID != d.TenantID {
		return nil, ErrGrantInvalid
	}
	id := g.userID
	return &id, nil
}
