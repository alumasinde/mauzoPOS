// Package tax owns the KRA tax types (A–E) and their effective-dated rates.
// Rates are set by law, so they are platform-wide: platform admins record a
// change with the date it takes effect; sales use the rate in force on the
// day they were made.
package tax

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/pkg/taxcalc"
)

// Permissions.
const (
	PermRateView         = "tax.rate.view"
	PermPlatformRateView = "platform.tax.view"
	PermPlatformRateEdit = "platform.tax.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermRateView, Module: "tax", Description: "View tax types and VAT rates"},
		authz.Permission{Code: PermPlatformRateView, Description: "View statutory tax rates"},
		authz.Permission{Code: PermPlatformRateEdit, Description: "Record statutory tax rate changes", Sensitive: true},
	)
}

// Rate is one effective-dated rate row.
type Rate struct {
	ID            uint64          `db:"id" json:"id"`
	Code          string          `db:"code" json:"code"`
	Rate          decimal.Decimal `db:"rate" json:"rate"`
	EffectiveFrom time.Time       `db:"effective_from" json:"effective_from"`
	Note          string          `db:"note" json:"note"`
	CreatedAt     time.Time       `db:"created_at" json:"created_at"`
}

// TypeView is a tax type with its current rate and history (newest first).
type TypeView struct {
	Code    string          `json:"code"`
	Label   string          `json:"label"`
	Charges bool            `json:"charges_vat"`
	Current decimal.Decimal `json:"current_rate"`
	History []Rate          `json:"history"`
}

// Errors.
var (
	ErrBadCode   = httpx.NewError(422, "tax_code_invalid", "Tax type must be one of A, B, C, D, E.")
	ErrBadRate   = httpx.NewError(422, "tax_rate_invalid", "The rate must be between 0 and 100.")
	ErrPastDate  = httpx.NewError(422, "tax_rate_past", "A rate change cannot take effect before today — past sales keep the rate they were charged.")
	ErrNotFuture = httpx.NewError(409, "tax_rate_in_force", "Only a change that has not taken effect yet can be removed.")
	ErrNotFound  = httpx.ErrNotFound
)

// cacheTTL bounds how long a rate change takes to reach every API process.
const cacheTTL = time.Minute

// Service resolves rates (cached) and records changes.
type Service struct {
	db  *sqlx.DB
	now func() time.Time

	mu     sync.Mutex
	rows   []Rate // ascending by code, effective_from
	loaded time.Time
}

// NewService builds the tax service.
func NewService(conn *sqlx.DB) *Service { return &Service{db: conn, now: time.Now} }

func (s *Service) load(ctx context.Context) ([]Rate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows != nil && s.now().Sub(s.loaded) < cacheTTL {
		return s.rows, nil
	}
	var rows []Rate
	if err := s.db.SelectContext(ctx, &rows,
		`SELECT id, code, rate, effective_from, note, created_at FROM tax_rates ORDER BY code, effective_from`); err != nil {
		if s.rows != nil {
			return s.rows, nil // keep serving the last good table on a DB hiccup
		}
		return nil, err
	}
	s.rows, s.loaded = rows, s.now()
	return rows, nil
}

func (s *Service) invalidate() {
	s.mu.Lock()
	s.rows = nil
	s.mu.Unlock()
}

// RateAt is the rate of tax type code in force on day at (Nairobi calendar
// date of the sale). Before the first recorded rate, the earliest applies.
func (s *Service) RateAt(ctx context.Context, code string, at time.Time) (decimal.Decimal, error) {
	if !taxcalc.Valid(code) {
		return decimal.Zero, ErrBadCode
	}
	rows, err := s.load(ctx)
	if err != nil {
		return decimal.Zero, err
	}
	day := dayOf(at)
	var found *Rate
	for i := range rows {
		r := &rows[i]
		if r.Code != code {
			continue
		}
		if dateOf(r.EffectiveFrom).After(day) {
			if found == nil {
				found = r // before the first recorded rate: the earliest applies
			}
			break
		}
		found = r
	}
	if found == nil {
		return taxcalc.DefaultRates[code], nil
	}
	return found.Rate, nil
}

// RatesAt returns every tax type's rate on a day.
func (s *Service) RatesAt(ctx context.Context, at time.Time) (map[string]decimal.Decimal, error) {
	out := map[string]decimal.Decimal{}
	for _, c := range taxcalc.Codes {
		r, err := s.RateAt(ctx, c, at)
		if err != nil {
			return nil, err
		}
		out[c] = r
	}
	return out, nil
}

// nairobi is the calendar the effective dates are written in.
var nairobi = func() *time.Location {
	if l, err := time.LoadLocation("Africa/Nairobi"); err == nil {
		return l
	}
	return time.FixedZone("EAT", 3*3600)
}()

// dayOf is the Nairobi calendar date of an instant (a sale, "now").
func dayOf(t time.Time) time.Time {
	y, m, d := t.In(nairobi).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// dateOf is the date stored in a DATE column (scanned as midnight UTC).
func dateOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Types lists the five tax types with current rate and history.
func (s *Service) Types(ctx context.Context) ([]TypeView, error) {
	rows, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]TypeView, 0, len(taxcalc.Codes))
	for _, c := range taxcalc.Codes {
		cur, err := s.RateAt(ctx, c, now)
		if err != nil {
			return nil, err
		}
		v := TypeView{Code: c, Label: taxcalc.Labels[c], Charges: taxcalc.Charges(c), Current: cur, History: []Rate{}}
		for i := len(rows) - 1; i >= 0; i-- {
			if rows[i].Code == c {
				v.History = append(v.History, rows[i])
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// AddInput records a statutory change.
type AddInput struct {
	Code          string `json:"code"`
	Rate          string `json:"rate"`
	EffectiveFrom string `json:"effective_from"` // YYYY-MM-DD
	Note          string `json:"note"`
}

// Add records a rate change taking effect on a date (today or later).
func (s *Service) Add(ctx context.Context, in AddInput, by uint64) (Rate, error) {
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !taxcalc.Valid(code) {
		return Rate{}, ErrBadCode
	}
	rate, err := decimal.NewFromString(strings.TrimSpace(in.Rate))
	if err != nil || rate.IsNegative() || rate.GreaterThan(decimal.NewFromInt(100)) {
		return Rate{}, ErrBadRate
	}
	if !taxcalc.Charges(code) && !rate.IsZero() {
		return Rate{}, httpx.NewError(422, "tax_rate_invalid", "Exempt, zero-rated and non-VAT supplies carry no VAT.")
	}
	eff, err := time.Parse("2006-01-02", strings.TrimSpace(in.EffectiveFrom))
	if err != nil {
		return Rate{}, httpx.ErrValidation.WithDetails(map[string]any{"effective_from": "use YYYY-MM-DD"})
	}
	if eff.Before(dayOf(s.now())) {
		return Rate{}, ErrPastDate
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 160 {
		note = note[:160]
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO tax_rates (code, rate, effective_from, note, created_by) VALUES (?, ?, ?, ?, ?)`,
		code, rate, eff.Format("2006-01-02"), note, by)
	if err != nil {
		if db.IsDuplicate(err) {
			return Rate{}, httpx.NewError(409, "tax_rate_exists", "A rate for that type already takes effect on that date.")
		}
		return Rate{}, err
	}
	s.invalidate()
	var r Rate
	err = s.db.GetContext(ctx, &r,
		`SELECT id, code, rate, effective_from, note, created_at FROM tax_rates WHERE code = ? AND effective_from = ?`,
		code, eff.Format("2006-01-02"))
	return r, err
}

// Remove deletes a change that has not taken effect yet.
func (s *Service) Remove(ctx context.Context, id uint64) error {
	var r Rate
	err := s.db.GetContext(ctx, &r,
		`SELECT id, code, rate, effective_from, note, created_at FROM tax_rates WHERE id = ?`, id)
	if err != nil {
		return ErrNotFound
	}
	if !dateOf(r.EffectiveFrom).After(dayOf(s.now())) {
		return ErrNotFuture
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM tax_rates WHERE id = ?`, id); err != nil {
		return err
	}
	s.invalidate()
	return nil
}

// RefreshProductRates writes today's rate into products.vat_rate for every
// product with a tax type, so tills (which price from vat_rate) follow a
// rate change on the day it takes effect. Idempotent.
func (s *Service) RefreshProductRates(ctx context.Context) (int64, error) {
	rates, err := s.RatesAt(ctx, s.now())
	if err != nil {
		return 0, err
	}
	var total int64
	for code, rate := range rates {
		var v any = rate
		if code == taxcalc.CodeNonVAT {
			v = nil // non-VAT: no VAT line at all
		}
		res, err := s.db.ExecContext(ctx,
			`UPDATE products SET vat_rate = ? WHERE tax_code = ? AND NOT (vat_rate <=> ?)`, v, code, v)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
