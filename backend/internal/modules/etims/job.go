package etims

import (
	"context"
	"time"
)

// Job sends every queued invoice (worker; every 30 s).
type Job struct{ svc *Service }

// NewJob builds the sweep job.
func NewJob(svc *Service) *Job { return &Job{svc: svc} }

// Name implements worker.Job.
func (*Job) Name() string { return "etims-sweep" }

// Interval implements worker.Job. KRA asks for transmission at least every
// 15 minutes; tills normally wait for the signature at checkout anyway.
func (*Job) Interval() time.Duration { return 30 * time.Second }

// Run implements worker.Job.
func (j *Job) Run(ctx context.Context) error { return j.svc.Sweep(ctx) }
