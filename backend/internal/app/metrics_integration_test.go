package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"mauzo/internal/testutil"
)

// Every collector's SQL runs against the real schema (a typo would only
// show up as mauzo_scrape_errors in production).
func TestMetricsCollectorsQueryTheSchema(t *testing.T) {
	conn := testutil.DB(t)
	m := newMetrics(conn)
	var buf bytes.Buffer
	m.Write(context.Background(), &buf)
	out := buf.String()
	if !strings.Contains(out, "mauzo_scrape_errors 0") {
		t.Fatalf("a collector failed:\n%s", out)
	}
	for _, want := range []string{
		`mauzo_pos_terminals{state="online"}`, `mauzo_pos_offline_sales{state="pending"}`,
		`mauzo_sync_open_items{kind="refused_upload"}`, "mauzo_db_open_connections",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}
