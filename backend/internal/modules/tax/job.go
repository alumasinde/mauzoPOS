package tax

import (
	"context"
	"time"
)

// RefreshJob keeps products.vat_rate on the rate in force today, so a rate
// change recorded in advance reaches tills (including offline price kits)
// on its effective date without anyone editing products (worker; hourly).
type RefreshJob struct{ svc *Service }

// NewRefreshJob builds the job.
func NewRefreshJob(svc *Service) *RefreshJob { return &RefreshJob{svc: svc} }

// Name implements worker.Job.
func (*RefreshJob) Name() string { return "tax-rate-refresh" }

// Interval implements worker.Job.
func (*RefreshJob) Interval() time.Duration { return time.Hour }

// Run implements worker.Job.
func (j *RefreshJob) Run(ctx context.Context) error {
	_, err := j.svc.RefreshProductRates(ctx)
	return err
}
