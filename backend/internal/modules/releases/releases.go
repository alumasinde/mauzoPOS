// Package releases manages Windows POS (till) builds: the platform publishes
// a version per channel, and each till's heartbeat answers whether a newer
// one exists and whether the till's own version is still supported.
package releases

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
)

// Permissions (platform scope).
const (
	PermView   = "platform.appversion.view"
	PermManage = "platform.appversion.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermView, Description: "View POS app releases"},
		authz.Permission{Code: PermManage, Description: "Publish and withdraw POS app releases", Sensitive: true},
	)
}

// Channels.
const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
)

// Release is one published till build.
type Release struct {
	ID           uint64    `db:"id" json:"id"`
	Version      string    `db:"version" json:"version"`
	Channel      string    `db:"channel" json:"channel"`
	DownloadURL  string    `db:"download_url" json:"download_url"`
	SHA256       string    `db:"sha256" json:"sha256"`
	Notes        *string   `db:"notes" json:"notes"`
	MinSupported *string   `db:"min_supported" json:"min_supported"`
	Status       string    `db:"status" json:"status"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
}

// Update is what a till is told on its heartbeat.
type Update struct {
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
	Notes       string `json:"notes"`
	// Required: the till's version is below the latest release's minimum.
	Required bool `json:"required"`
}

// Errors.
var (
	ErrVersion   = httpx.NewError(422, "release_version_invalid", "Use a version like 1.4.2.")
	ErrURL       = httpx.NewError(422, "release_url_invalid", "The download link must be an https:// URL.")
	ErrSHA       = httpx.NewError(422, "release_sha_invalid", "The checksum must be the installer's SHA-256 (64 hex characters).")
	ErrChannel   = httpx.NewError(422, "release_channel_invalid", "Channel must be stable or beta.")
	ErrMinAbove  = httpx.NewError(422, "release_min_invalid", "The minimum supported version cannot be above this release.")
	ErrDuplicate = httpx.NewError(409, "release_exists", "That version is already published on this channel.")
	ErrNotFound  = httpx.NewError(404, "release_not_found", "Release not found.")
)

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

// version is a parsed semantic version; ok=false for "dev" and other
// unversioned builds (never told to update).
type version struct {
	major, minor, patch int
	pre                 string
	ok                  bool
}

func parse(v string) version {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return version{}
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	return version{major: a, minor: b, patch: c, pre: m[4], ok: true}
}

// Compare orders two versions (-1, 0, 1). A pre-release sorts before its
// release (1.2.0-beta.1 < 1.2.0).
func Compare(x, y string) int {
	a, b := parse(x), parse(y)
	for _, d := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		switch {
		case d[0] < d[1]:
			return -1
		case d[0] > d[1]:
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	case a.pre < b.pre:
		return -1
	default:
		return 1
	}
}

// Service owns releases.
type Service struct {
	db *sqlx.DB
}

// NewService builds the service.
func NewService(conn *sqlx.DB) *Service { return &Service{db: conn} }

const cols = `id, version, channel, download_url, sha256, notes, min_supported, status, created_at`

// List returns every release, newest first.
func (s *Service) List(ctx context.Context) ([]Release, error) {
	out := []Release{}
	err := s.db.SelectContext(ctx, &out, `SELECT `+cols+` FROM app_releases ORDER BY created_at DESC, id DESC`)
	return out, err
}

// Input publishes a release.
type Input struct {
	Version      string `json:"version"`
	Channel      string `json:"channel"`
	DownloadURL  string `json:"download_url"`
	SHA256       string `json:"sha256"`
	Notes        string `json:"notes"`
	MinSupported string `json:"min_supported"`
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Publish validates and stores a release.
func (s *Service) Publish(ctx context.Context, in Input, by uint64) (Release, error) {
	in.Version = strings.TrimPrefix(strings.TrimSpace(in.Version), "v")
	in.Channel = strings.ToLower(strings.TrimSpace(in.Channel))
	if in.Channel == "" {
		in.Channel = ChannelStable
	}
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	in.MinSupported = strings.TrimPrefix(strings.TrimSpace(in.MinSupported), "v")
	switch {
	case !parse(in.Version).ok:
		return Release{}, ErrVersion
	case in.Channel != ChannelStable && in.Channel != ChannelBeta:
		return Release{}, ErrChannel
	case !httpsURL(in.DownloadURL):
		return Release{}, ErrURL
	case in.SHA256 != "" && !shaRe.MatchString(in.SHA256):
		return Release{}, ErrSHA
	case in.MinSupported != "" && !parse(in.MinSupported).ok:
		return Release{}, ErrVersion
	case in.MinSupported != "" && Compare(in.MinSupported, in.Version) > 0:
		return Release{}, ErrMinAbove
	}
	var notes, minSup any
	if n := strings.TrimSpace(in.Notes); n != "" {
		notes = n
	}
	if in.MinSupported != "" {
		minSup = in.MinSupported
	}
	var creator any
	if by != 0 {
		creator = by
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO app_releases (version, channel, download_url, sha256, notes,
		min_supported, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.Version, in.Channel, strings.TrimSpace(in.DownloadURL), in.SHA256, notes, minSup, creator)
	if db.IsDuplicate(err) {
		return Release{}, ErrDuplicate
	}
	if err != nil {
		return Release{}, err
	}
	id, _ := res.LastInsertId()
	var r Release
	err = s.db.GetContext(ctx, &r, `SELECT `+cols+` FROM app_releases WHERE id = ?`, id)
	return r, err
}

// Withdraw stops offering a release (a bad build); tills fall back to the
// previous one.
func (s *Service) Withdraw(ctx context.Context, id uint64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE app_releases SET status = 'withdrawn' WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Check tells a till running current on channel whether to update. nil =
// up to date (or an unversioned development build).
func (s *Service) Check(ctx context.Context, current, channel string) (*Update, error) {
	if !parse(current).ok {
		return nil, nil //nolint:nilnil // dev build: never prompted
	}
	if channel != ChannelBeta {
		channel = ChannelStable
	}
	channels := []string{ChannelStable}
	if channel == ChannelBeta { // beta tills also get stable releases
		channels = append(channels, ChannelBeta)
	}
	q, args, err := sqlx.In(`SELECT `+cols+` FROM app_releases WHERE status = 'published' AND channel IN (?)`, channels)
	if err != nil {
		return nil, err
	}
	var rows []Release
	if err := s.db.SelectContext(ctx, &rows, s.db.Rebind(q), args...); err != nil {
		return nil, err
	}
	var latest *Release
	for i := range rows {
		if latest == nil || Compare(rows[i].Version, latest.Version) > 0 {
			latest = &rows[i]
		}
	}
	if latest == nil || Compare(latest.Version, current) <= 0 {
		return nil, nil //nolint:nilnil // up to date
	}
	u := &Update{Version: latest.Version, DownloadURL: latest.DownloadURL, SHA256: latest.SHA256}
	if latest.Notes != nil {
		u.Notes = *latest.Notes
	}
	for _, r := range rows { // any published minimum above the till's version
		if r.MinSupported != nil && Compare(current, *r.MinSupported) < 0 {
			u.Required = true
		}
	}
	return u, nil
}

func httpsURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Scheme == "https" && u.Host != ""
}
