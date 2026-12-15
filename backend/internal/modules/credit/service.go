package credit

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/customers"
)

// Sentinel errors.
var (
	ErrNotFound      = httpx.ErrNotFound
	ErrMethodInvalid = httpx.NewError(422, "method_invalid", "Repayments accept cash, M-Pesa, card or bank.")
)

// Service owns credit-account rules.
type Service struct {
	conn      *sqlx.DB
	repo      *Repo
	customers *customers.Repo
}

// NewService builds a Service.
func NewService(conn *sqlx.DB, repo *Repo, customers *customers.Repo) *Service {
	return &Service{conn: conn, repo: repo, customers: customers}
}

// PayRequest is POST /t/credit/repayments input.
type PayRequest struct {
	CustomerID string `json:"customer_id"` // public id
	Amount     string `json:"amount"`
	Method     string `json:"method"`
	Reference  string `json:"reference"`
	Note       string `json:"note"`
}

// RecordPayment posts a repayment and returns it with the new balance.
func (s *Service) RecordPayment(ctx context.Context, actor identity.Actor, req PayRequest) (Payment, decimal.Decimal, error) {
	fields := map[string]any{}
	amount, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil || amount.LessThanOrEqual(decimal.Zero) {
		fields["amount"] = "must be a positive number"
	}
	method := strings.ToLower(strings.TrimSpace(req.Method))
	if !RepayMethods[method] {
		fields["method"] = "invalid"
	}
	if len(fields) > 0 {
		return Payment{}, decimal.Zero, httpx.ErrValidation.WithDetails(fields)
	}
	c, err := s.customers.ByPublicID(ctx, actor.TenantID, req.CustomerID)
	if err != nil {
		return Payment{}, decimal.Zero, ErrNotFound
	}
	p := Payment{
		TenantID: actor.TenantID, PublicID: security.NewPublicID(),
		CustomerID: c.ID, Amount: amount, Method: method,
		Reference: strings.TrimSpace(req.Reference), Note: strings.TrimSpace(req.Note),
		ReceivedBy: actor.ID,
	}
	balance := decimal.Zero
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		if err := s.repo.LockCustomer(ctx, tx, actor.TenantID, c.ID); err != nil {
			return err
		}
		if err := s.repo.Create(ctx, tx, &p); err != nil {
			return err
		}
		b, err := s.customers.OutstandingCreditOn(ctx, tx, actor.TenantID, c.ID)
		if err != nil {
			return err
		}
		balance = b
		return nil
	})
	return p, balance, err
}

// Recent lists the tenant's latest repayments.
func (s *Service) Recent(ctx context.Context, tenantID uint64) ([]RecentRow, error) {
	return s.repo.Recent(ctx, tenantID, 100)
}

// Statement is a customer's credit account: limit, balance and the merged
// charge/repayment timeline with a running balance.
type Statement struct {
	Customer    customers.Response `json:"customer"`
	Limit       *string            `json:"credit_limit"`
	Outstanding string             `json:"outstanding"`
	Entries     []StatementEntry   `json:"entries"`
}

// GetStatement builds the statement for a customer public id.
func (s *Service) GetStatement(ctx context.Context, tenantID uint64, customerPublic string) (Statement, error) {
	c, err := s.customers.ByPublicID(ctx, tenantID, customerPublic)
	if err != nil {
		return Statement{}, ErrNotFound
	}
	entries, err := s.repo.Statement(ctx, tenantID, c.ID)
	if err != nil {
		return Statement{}, err
	}
	out, err := s.customers.OutstandingCredit(ctx, tenantID, c.ID)
	if err != nil {
		return Statement{}, err
	}
	st := Statement{Customer: customers.ToResponse(c), Outstanding: out.StringFixed(2), Entries: entries}
	if c.CreditLimit != nil {
		l := c.CreditLimit.StringFixed(2)
		st.Limit = &l
	}
	return st, nil
}
