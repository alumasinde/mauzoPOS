package app

import (
	"context"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/metrics"
)

// newMetrics builds the /metrics registry with the database pool and the
// platform-wide offline-sync gauges an operator alerts on.
func newMetrics(conn *sqlx.DB) *metrics.Registry {
	m := metrics.New(Version)
	pool := func(name, help string, v func() float64) {
		m.Register(metrics.Gauge{Name: name, Help: help, Collect: func(context.Context) ([]metrics.Sample, error) {
			return []metrics.Sample{{Value: v()}}, nil
		}})
	}
	pool("mauzo_db_open_connections", "Open database connections.", func() float64 { return float64(conn.Stats().OpenConnections) })
	pool("mauzo_db_in_use_connections", "Database connections in use.", func() float64 { return float64(conn.Stats().InUse) })
	pool("mauzo_db_wait_count", "Total waits for a free database connection.", func() float64 { return float64(conn.Stats().WaitCount) })
	pool("mauzo_db_wait_seconds", "Total time spent waiting for a database connection.",
		func() float64 { return conn.Stats().WaitDuration.Seconds() })

	m.Register(metrics.Gauge{
		Name: "mauzo_pos_terminals",
		Help: "Activated tills by whether they sent a heartbeat in the last 5 minutes.",
		Collect: func(ctx context.Context) ([]metrics.Sample, error) {
			var row struct {
				Online  float64 `db:"online"`
				Offline float64 `db:"offline"`
			}
			err := conn.GetContext(ctx, &row, `
				SELECT COALESCE(SUM(last_seen_at >= UTC_TIMESTAMP(3) - INTERVAL 5 MINUTE), 0) AS online,
				       COALESCE(SUM(last_seen_at IS NULL OR last_seen_at < UTC_TIMESTAMP(3) - INTERVAL 5 MINUTE), 0) AS offline
				FROM pos_terminals WHERE status = 'active'`)
			return []metrics.Sample{
				{Labels: map[string]string{"state": "online"}, Value: row.Online},
				{Labels: map[string]string{"state": "offline"}, Value: row.Offline},
			}, err
		},
	})
	m.Register(metrics.Gauge{
		Name: "mauzo_pos_offline_sales",
		Help: "Offline sales the tills last reported: waiting to upload, or refused.",
		Collect: func(ctx context.Context) ([]metrics.Sample, error) {
			var row struct {
				Pending float64 `db:"pending"`
				Failed  float64 `db:"failed"`
			}
			err := conn.GetContext(ctx, &row, `
				SELECT COALESCE(SUM(sync_pending), 0) AS pending, COALESCE(SUM(sync_failed), 0) AS failed
				FROM pos_terminals WHERE status = 'active'`)
			return []metrics.Sample{
				{Labels: map[string]string{"state": "pending"}, Value: row.Pending},
				{Labels: map[string]string{"state": "failed"}, Value: row.Failed},
			}, err
		},
	})
	m.Register(metrics.Gauge{
		Name: "mauzo_sync_open_items",
		Help: "Offline-sync items waiting for a person: conflicts to review, refused uploads.",
		Collect: func(ctx context.Context) ([]metrics.Sample, error) {
			var conflicts, dead float64
			if err := conn.GetContext(ctx, &conflicts, `SELECT COUNT(*) FROM sync_conflicts WHERE status = 'open'`); err != nil {
				return nil, err
			}
			if err := conn.GetContext(ctx, &dead, `SELECT COUNT(*) FROM sync_dead_letters WHERE status = 'open'`); err != nil {
				return nil, err
			}
			return []metrics.Sample{
				{Labels: map[string]string{"kind": "conflict"}, Value: conflicts},
				{Labels: map[string]string{"kind": "refused_upload"}, Value: dead},
			}, nil
		},
	})
	return m
}
