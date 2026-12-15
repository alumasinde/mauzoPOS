// Package notifications produces the top-bar bell feed. Notifications are
// derived live from operational state (low stock, expiring batches,
// unallocated M-Pesa, pending variance reviews, overdue supplier invoices)
// rather than stored - a dismissal row per user marks what has been read.
package notifications

import "time"

// Notification is one derived item in the bell feed.
type Notification struct {
	Key      string    `json:"key"`
	Kind     string    `json:"kind"`
	Severity string    `json:"severity"` // info | warn | danger
	Title    string    `json:"title"`
	Body     string    `json:"body"`
	Link     string    `json:"link"`
	At       time.Time `json:"at"`
	Read     bool      `json:"read"`
}

// Severity levels.
const (
	SevInfo   = "info"
	SevWarn   = "warn"
	SevDanger = "danger"
)
