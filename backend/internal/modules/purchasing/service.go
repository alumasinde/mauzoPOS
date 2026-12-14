package purchasing

import (
	"context"
	"slices"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/inventory"
)

// Products is the slice of the catalog service purchasing needs: resolve a
// product (with variants) to internal ids and check it can be stocked.
type Products interface {
	Get(ctx context.Context, tenantID uint64, publicID string) (catalog.Product, error)
}

// Branches resolves branch public ids to internal ids within a tenant.
type Branches interface {
	BranchByPublicID(ctx context.Context, tenantID uint64, publicID string) (uint64, error)
}

// Stock posts inventory movements inside a caller-owned transaction
// (inventory.Service).
type Stock interface {
	PostStockInTx(ctx context.Context, tx *sqlx.Tx, tenantID, actorID, branchID uint64,
		kind, refType, refID, reason, note string, items []inventory.LineRequest, sign int) error
}

// Service implements the purchasing surface: suppliers, purchase orders,
// receiving, supplier returns, invoices and payments.
type Service struct {
	conn     *sqlx.DB
	repo     *Repo
	orders   *OrdersRepo
	stock    Stock
	products Products
	branches Branches
}

// NewService wires the purchasing service.
func NewService(conn *sqlx.DB, repo *Repo, orders *OrdersRepo, stock Stock, products Products, branches Branches) *Service {
	return &Service{conn: conn, repo: repo, orders: orders, stock: stock, products: products, branches: branches}
}

// ---- suppliers ---------------------------------------------------------------

// CreateSupplier validates and stores a new supplier.
func (s *Service) CreateSupplier(ctx context.Context, actor identity.Actor, in SupplierInput) (Supplier, error) {
	if err := validateSupplier(in); err != nil {
		return Supplier{}, err
	}
	sup := Supplier{
		TenantID: actor.TenantID, PublicID: security.NewPublicID(),
		Code: in.Code, Name: in.Name, ContactName: in.ContactName,
		Phone: in.Phone, Email: in.Email, KraPin: in.KraPin,
		Address: in.Address, PaymentTerms: in.PaymentTerms, Notes: in.Notes,
		Status: SupplierActive,
	}
	if err := s.repo.InsertSupplier(ctx, &sup); err != nil {
		return Supplier{}, err
	}
	return s.repo.SupplierByPublic(ctx, actor.TenantID, sup.PublicID)
}

// UpdateSupplier edits a supplier's details.
func (s *Service) UpdateSupplier(ctx context.Context, actor identity.Actor, publicID string, in SupplierInput) (Supplier, error) {
	if err := validateSupplier(in); err != nil {
		return Supplier{}, err
	}
	sup, err := s.repo.SupplierByPublic(ctx, actor.TenantID, publicID)
	if err != nil {
		return Supplier{}, err
	}
	sup.Code, sup.Name, sup.ContactName = in.Code, in.Name, in.ContactName
	sup.Phone, sup.Email, sup.KraPin = in.Phone, in.Email, in.KraPin
	sup.Address, sup.PaymentTerms, sup.Notes = in.Address, in.PaymentTerms, in.Notes
	if err := s.repo.UpdateSupplier(ctx, &sup); err != nil {
		return Supplier{}, err
	}
	return s.repo.SupplierByPublic(ctx, actor.TenantID, publicID)
}

// ArchiveSupplier marks a supplier inactive once nothing is open against it.
func (s *Service) ArchiveSupplier(ctx context.Context, actor identity.Actor, publicID string) error {
	id, err := s.repo.SupplierIDByPublic(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return err
	}
	orders, invoices, err := s.repo.SupplierOpen(ctx, actor.TenantID, id)
	if err != nil {
		return err
	}
	if orders+invoices > 0 {
		return ErrSupplierActive
	}
	return s.repo.ArchiveSupplier(ctx, actor.TenantID, id)
}

// Suppliers lists suppliers with their balance summary.
func (s *Service) Suppliers(ctx context.Context, tenantID uint64, status, search string, pg httpx.Page) ([]Supplier, int, error) {
	return s.repo.ListSuppliers(ctx, tenantID, status, search, pg)
}

// SupplierByPublic returns one supplier with its balance summary.
func (s *Service) SupplierByPublic(ctx context.Context, tenantID uint64, publicID string) (Supplier, error) {
	return s.repo.SupplierByPublic(ctx, tenantID, publicID)
}

func validateSupplier(in SupplierInput) error {
	details := map[string]any{}
	if in.Name == "" {
		details["name"] = "required"
	}
	if len(details) > 0 {
		return httpx.ErrValidation.WithDetails(details)
	}
	return nil
}

// ---- invoices ---------------------------------------------------------------

// CreateInvoice records a supplier bill. invoice_no is deduplicated per
// supplier; the optional order link must belong to the same supplier.
func (s *Service) CreateInvoice(ctx context.Context, actor identity.Actor, in InvoiceInput) (Invoice, error) {
	supplierID, err := s.repo.SupplierIDByPublic(ctx, s.conn, actor.TenantID, in.SupplierID)
	if err != nil {
		return Invoice{}, err
	}
	amount, err := decimal.NewFromString(in.Amount)
	if err != nil || !amount.IsPositive() {
		return Invoice{}, ErrBadAmount
	}
	if in.InvoiceNo == "" {
		return Invoice{}, httpx.ErrValidation.WithDetails(map[string]any{"invoice_no": "required"})
	}
	invDate, err := time.Parse("2006-01-02", in.InvoiceDate)
	if err != nil {
		return Invoice{}, httpx.ErrValidation.WithDetails(map[string]any{"invoice_date": "YYYY-MM-DD"})
	}
	var due *time.Time
	if in.DueDate != nil {
		d, err := time.Parse("2006-01-02", *in.DueDate)
		if err != nil {
			return Invoice{}, httpx.ErrValidation.WithDetails(map[string]any{"due_date": "YYYY-MM-DD"})
		}
		due = &d
	}
	inv := Invoice{
		TenantID: actor.TenantID, SupplierID: supplierID,
		PublicID: security.NewPublicID(), InvoiceNo: in.InvoiceNo,
		InvoiceDate: invDate, DueDate: due, Amount: amount,
		Status: InvUnpaid, Note: in.Note, CreatedBy: actor.ID,
	}
	if in.OrderID != "" {
		o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, in.OrderID)
		if err != nil {
			return Invoice{}, err
		}
		if o.SupplierID != supplierID {
			return Invoice{}, httpx.ErrValidation.WithDetails(map[string]any{"order_id": "order belongs to another supplier"})
		}
		inv.OrderID = &o.ID
	}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		return s.repo.InsertInvoice(ctx, tx, &inv)
	})
	if isDup(err) {
		return Invoice{}, ErrDupInvoiceNo
	}
	if err != nil {
		return Invoice{}, err
	}
	return s.repo.InvoiceByPublic(ctx, s.conn, actor.TenantID, inv.PublicID)
}

// Invoices lists supplier invoices.
func (s *Service) Invoices(ctx context.Context, tenantID uint64, supplierPub, status string, pg httpx.Page) ([]Invoice, int, error) {
	var supplierID uint64
	if supplierPub != "" {
		id, err := s.repo.SupplierIDByPublic(ctx, s.conn, tenantID, supplierPub)
		if err != nil {
			return nil, 0, err
		}
		supplierID = id
	}
	return s.repo.ListInvoices(ctx, tenantID, supplierID, status, pg)
}

// InvoiceByPublic returns one invoice.
func (s *Service) InvoiceByPublic(ctx context.Context, tenantID uint64, publicID string) (Invoice, error) {
	return s.repo.InvoiceByPublic(ctx, s.conn, tenantID, publicID)
}

// VoidInvoice cancels a bill that has no payments yet.
func (s *Service) VoidInvoice(ctx context.Context, tenantID uint64, publicID string) error {
	inv, err := s.repo.InvoiceByPublic(ctx, s.conn, tenantID, publicID)
	if err != nil {
		return err
	}
	return s.repo.VoidInvoice(ctx, tenantID, inv.ID)
}

// ---- payments ---------------------------------------------------------------

// RecordPayment pays a supplier, optionally against one invoice. The invoice
// (when given) must belong to the supplier and have room left on its
// outstanding amount; paid/status update inside the same transaction.
func (s *Service) RecordPayment(ctx context.Context, actor identity.Actor, in PaymentInput) (SupplierPayment, error) {
	supplierID, err := s.repo.SupplierIDByPublic(ctx, s.conn, actor.TenantID, in.SupplierID)
	if err != nil {
		return SupplierPayment{}, err
	}
	amount, err := decimal.NewFromString(in.Amount)
	if err != nil || !amount.IsPositive() {
		return SupplierPayment{}, ErrBadAmount
	}
	if !slices.Contains(PaymentMethods, in.Method) {
		return SupplierPayment{}, ErrBadMethod
	}
	paidAt := time.Now()
	if in.PaidAt != nil {
		t, err := time.Parse(time.RFC3339, *in.PaidAt)
		if err != nil {
			return SupplierPayment{}, httpx.ErrValidation.WithDetails(map[string]any{"paid_at": "RFC3339"})
		}
		paidAt = t
	}
	var invoiceID *uint64
	var invoice *Invoice
	if in.InvoiceID != "" {
		inv, err := s.repo.InvoiceByPublic(ctx, s.conn, actor.TenantID, in.InvoiceID)
		if err != nil {
			return SupplierPayment{}, err
		}
		if inv.SupplierID != supplierID {
			return SupplierPayment{}, httpx.ErrValidation.WithDetails(map[string]any{"invoice_id": "invoice belongs to another supplier"})
		}
		if inv.Status == InvPaid || inv.Status == InvVoided {
			return SupplierPayment{}, ErrInvoicePaid
		}
		invoice = &inv
		invoiceID = &inv.ID
	}
	p := SupplierPayment{
		TenantID: actor.TenantID, SupplierID: supplierID, InvoiceID: invoiceID,
		PublicID: security.NewPublicID(), Method: in.Method, Amount: amount,
		Reference: in.Reference, PaidAt: paidAt, CreatedBy: actor.ID,
	}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		no, err := s.orders.NextCounter(ctx, tx, actor.TenantID, counterPayment)
		if err != nil {
			return err
		}
		p.PaymentNo = no
		if invoice != nil {
			if amount.GreaterThan(invoice.Outstanding()) {
				return ErrOverpay
			}
			if err := s.repo.AddInvoicePayment(ctx, tx, invoice.ID, amount); err != nil {
				return err
			}
		}
		return s.repo.InsertPayment(ctx, tx, &p)
	})
	if err != nil {
		return SupplierPayment{}, err
	}
	return s.paymentByPublic(ctx, actor.TenantID, p.PublicID)
}

// Payments lists supplier payments.
func (s *Service) Payments(ctx context.Context, tenantID uint64, supplierPub string, pg httpx.Page) ([]SupplierPayment, int, error) {
	var supplierID uint64
	if supplierPub != "" {
		id, err := s.repo.SupplierIDByPublic(ctx, s.conn, tenantID, supplierPub)
		if err != nil {
			return nil, 0, err
		}
		supplierID = id
	}
	return s.repo.ListPayments(ctx, tenantID, supplierID, pg)
}

func (s *Service) paymentByPublic(ctx context.Context, tenantID uint64, publicID string) (SupplierPayment, error) {
	var p SupplierPayment
	err := s.conn.GetContext(ctx, &p,
		`SELECT `+paymentCols+` `+paymentJoins+` WHERE p.tenant_id=? AND p.public_id=?`,
		tenantID, publicID)
	return p, err
}
