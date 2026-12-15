package releases_test

import (
	"context"
	"errors"
	"testing"

	"mauzo/internal/modules/releases"
	"mauzo/internal/testutil"
)

func TestPublishAndCheck(t *testing.T) {
	conn := testutil.DB(t)
	testutil.Truncate(t, conn, "app_releases")
	ctx := context.Background()
	svc := releases.NewService(conn)
	pub := func(in releases.Input) releases.Release {
		t.Helper()
		r, err := svc.Publish(ctx, in, 0)
		if err != nil {
			t.Fatalf("publish %+v: %v", in, err)
		}
		return r
	}
	for _, bad := range []releases.Input{
		{Version: "1.2", DownloadURL: "https://x/y.exe"},
		{Version: "1.2.0", DownloadURL: "http://x/y.exe"},
		{Version: "1.2.0", DownloadURL: "https://x/y.exe", SHA256: "abc"},
		{Version: "1.2.0", DownloadURL: "https://x/y.exe", Channel: "nightly"},
		{Version: "1.2.0", DownloadURL: "https://x/y.exe", MinSupported: "1.3.0"},
	} {
		if _, err := svc.Publish(ctx, bad, 0); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	pub(releases.Input{Version: "1.1.0", DownloadURL: "https://dl.example.co.ke/MauzoPOS-1.1.0.exe"})
	r12 := pub(releases.Input{Version: "v1.2.0", DownloadURL: "https://dl.example.co.ke/MauzoPOS-1.2.0.exe",
		Notes: "eTIMS", MinSupported: "1.1.0"})
	pub(releases.Input{Version: "1.3.0-beta.1", Channel: "beta", DownloadURL: "https://dl.example.co.ke/b.exe"})
	if _, err := svc.Publish(ctx, releases.Input{Version: "1.2.0", DownloadURL: "https://x/y.exe"}, 0); !errors.Is(err, releases.ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}

	check := func(cur, ch string) *releases.Update {
		t.Helper()
		u, err := svc.Check(ctx, cur, ch)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	if u := check("1.2.0", "stable"); u != nil {
		t.Fatalf("up to date till told to update: %+v", u)
	}
	if u := check("dev", "stable"); u != nil {
		t.Fatal("dev build prompted")
	}
	if u := check("1.1.5", "stable"); u == nil || u.Version != "1.2.0" || u.Required {
		t.Fatalf("1.1.5: %+v", u)
	}
	if u := check("1.0.9", "stable"); u == nil || !u.Required {
		t.Fatalf("1.0.9 must be required: %+v", u)
	}
	if u := check("1.2.0", "beta"); u == nil || u.Version != "1.3.0-beta.1" {
		t.Fatalf("beta: %+v", u)
	}
	if err := svc.Withdraw(ctx, r12.ID); err != nil {
		t.Fatal(err)
	}
	if u := check("1.1.0", "stable"); u != nil {
		t.Fatalf("withdrawn release still offered: %+v", u)
	}
}
