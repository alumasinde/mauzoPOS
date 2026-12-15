package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"mauzo/internal/core/security"
)

// Cashier is a synced sign-in candidate.
type Cashier struct {
	ID          string   `db:"id" json:"id"`
	Name        string   `db:"name" json:"name"`
	RoleName    string   `db:"role_name" json:"role_name"`
	PINHash     string   `db:"pin_hash" json:"-"`
	Permissions []string `db:"-" json:"permissions"`
	// MaxDiscount is the role's manual-discount ceiling in percent of a
	// line's value (nil = no limit) — the server enforces the same rule.
	MaxDiscount *string `db:"-" json:"max_discount_percent,omitempty"`
}

// Cashiers lists synced sign-in candidates.
func (d *DB) Cashiers(ctx context.Context) ([]Cashier, error) {
	var rows []struct {
		ID       string `db:"id"`
		Name     string `db:"name"`
		RoleName string `db:"role_name"`
		Perms    string `db:"permissions"`
	}
	if err := d.SelectContext(ctx, &rows,
		`SELECT id, name, role_name, permissions FROM cashiers ORDER BY name`); err != nil {
		return nil, err
	}
	out := make([]Cashier, 0, len(rows))
	for _, r := range rows {
		c := Cashier{ID: r.ID, Name: r.Name, RoleName: r.RoleName}
		_ = json.Unmarshal([]byte(r.Perms), &c.Permissions)
		out = append(out, c)
	}
	return out, nil
}

// cashierRow is one synced cashier as stored.
type cashierRow struct {
	ID          string  `db:"id"`
	Name        string  `db:"name"`
	Role        string  `db:"role_name"`
	Hash        string  `db:"pin_hash"`
	Perms       string  `db:"permissions"`
	MaxDiscount *string `db:"max_discount"`
}

func (r cashierRow) cashier() Cashier {
	c := Cashier{ID: r.ID, Name: r.Name, RoleName: r.Role, MaxDiscount: r.MaxDiscount}
	_ = json.Unmarshal([]byte(r.Perms), &c.Permissions)
	if c.MaxDiscount != nil && *c.MaxDiscount == "" {
		c.MaxDiscount = nil
	}
	return c
}

func (d *DB) cashierRow(ctx context.Context, cashierID string) (cashierRow, error) {
	var row cashierRow
	err := d.GetContext(ctx, &row,
		`SELECT id, name, role_name, pin_hash, permissions, max_discount FROM cashiers WHERE id = ?`, cashierID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, ErrNotFound
	}
	return row, err
}

// CashierByID loads a synced cashier without checking a PIN (the server
// already verified it on an online sign-in).
func (d *DB) CashierByID(ctx context.Context, cashierID string) (Cashier, error) {
	row, err := d.cashierRow(ctx, cashierID)
	if err != nil {
		return Cashier{}, err
	}
	return row.cashier(), nil
}

// VerifyPIN checks a PIN against the synced argon2 hash — offline sign-in.
func (d *DB) VerifyPIN(ctx context.Context, cashierID, pin string) (Cashier, error) {
	row, err := d.cashierRow(ctx, cashierID)
	if err != nil {
		return Cashier{}, err
	}
	if err := security.VerifyPassword(pin, row.Hash); err != nil {
		return Cashier{}, errors.New("bad_pin")
	}
	return row.cashier(), nil
}

// AuthorizePIN finds any cashier holding perm whose PIN matches — the offline
// supervisor-override check. Returns the supervisor (id = user public id).
func (d *DB) AuthorizePIN(ctx context.Context, perm, pin string) (Cashier, error) {
	cashiers, err := d.Cashiers(ctx)
	if err != nil {
		return Cashier{}, err
	}
	for _, c := range cashiers {
		ok := false
		for _, p := range c.Permissions {
			if p == perm {
				ok = true
				break
			}
		}
		if !ok {
			continue
		}
		var hash string
		if err := d.GetContext(ctx, &hash,
			`SELECT pin_hash FROM cashiers WHERE id = ?`, c.ID); err != nil {
			continue
		}
		if security.VerifyPassword(pin, hash) == nil {
			return c, nil
		}
	}
	return Cashier{}, errors.New("bad_pin")
}

// HeldCart is a locally parked cart.
type HeldCart struct {
	ID        string `db:"id" json:"id"`
	Label     string `db:"label" json:"label"`
	Cart      string `db:"cart" json:"cart"`
	HeldBy    string `db:"held_by" json:"held_by"`
	CreatedAt string `db:"created_at" json:"created_at"`
	Synced    bool   `db:"synced" json:"synced"`
}

// HoldCart parks a cart locally.
func (d *DB) HoldCart(ctx context.Context, id, label, cart, heldBy string, synced bool) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO held_carts (id, label, cart, held_by, created_at, synced) VALUES (?,?,?,?,?,?)`,
		id, label, cart, heldBy, time.Now().UTC().Format(time.RFC3339), synced)
	return err
}

// HeldCarts lists parked carts (local + synced-server copies).
func (d *DB) HeldCarts(ctx context.Context) ([]HeldCart, error) {
	var out []HeldCart
	err := d.SelectContext(ctx, &out,
		`SELECT id, label, cart, held_by, created_at, synced FROM held_carts ORDER BY created_at DESC`)
	return out, err
}

// DeleteHeldCart removes a parked cart.
func (d *DB) DeleteHeldCart(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM held_carts WHERE id = ?`, id)
	return err
}

// Customer is a synced customer account for the credit-payment picker.
type Customer struct {
	ID            uint64  `db:"id" json:"id"`
	PublicID      string  `db:"public_id" json:"public_id"`
	Name          string  `db:"name" json:"name"`
	Phone         string  `db:"phone" json:"phone"`
	Code          string  `db:"code" json:"code"`
	CreditLimit   *string `db:"credit_limit" json:"credit_limit"`
	CreditBalance string  `db:"credit_balance" json:"credit_balance"`
}

// Customers lists active customer accounts.
func (d *DB) Customers(ctx context.Context, search string, limit int) ([]Customer, error) {
	q := `SELECT * FROM customers`
	args := []any{}
	if search != "" {
		q += ` WHERE name LIKE ? OR phone LIKE ? OR code LIKE ?`
		like := "%" + search + "%"
		args = append(args, like, like, like)
	}
	q += ` ORDER BY name LIMIT ?`
	args = append(args, limit)
	out := []Customer{}
	return out, d.SelectContext(ctx, &out, q, args...)
}
