package pos

import (
	"context"
	"time"

	"mauzo/internal/modules/releases"
)

// Fiscalizer submits completed sales to KRA eTIMS.
type Fiscalizer interface {
	SubmitSale(ctx context.Context, tenantID, branchID, saleID uint64, wait time.Duration)
}

// checkoutFiscalWait is how long an online checkout waits for KRA's
// signature before printing the receipt as "awaiting KRA signature" (the
// worker sends it shortly after; a reprint then carries the stamp).
const checkoutFiscalWait = 6 * time.Second

// BindFiscal attaches eTIMS.
func (s *Service) BindFiscal(f Fiscalizer) { s.fiscal = f }

// fiscalize sends a just-recorded sale. Online checkouts wait briefly so the
// first receipt carries the KRA stamp; offline uploads only queue it.
func (s *Service) fiscalize(ctx context.Context, d Device, saleID uint64, wait time.Duration) {
	if s.fiscal == nil || saleID == 0 {
		return
	}
	s.fiscal.SubmitSale(ctx, d.TenantID, d.BranchID, saleID, wait)
}

// Updates tells a till whether a newer build is published (releases.Service).
type Updates interface {
	Check(ctx context.Context, current, channel string) (*releases.Update, error)
}

// BindUpdates attaches the release channel.
func (s *Service) BindUpdates(u Updates) { s.updates = u }

// updateFor never fails a heartbeat.
func (s *Service) updateFor(ctx context.Context, version, channel string) *releases.Update {
	if s.updates == nil || version == "" {
		return nil
	}
	u, err := s.updates.Check(ctx, version, channel)
	if err != nil {
		return nil
	}
	return u
}
