// Package credit implements customer credit accounts on top of the customers
// module: credit-method sale payments raise the balance, recorded repayments
// reduce it, and the statement merges both timelines.
package credit

import "mauzo/internal/core/authz"

// Credit permissions.
const (
	PermAccountView   = "credit.account.view"
	PermPaymentCreate = "credit.payment.create"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermAccountView, Module: "credit", Description: "View credit accounts and statements"},
		authz.Permission{Code: PermPaymentCreate, Module: "credit", Description: "Record credit repayments"},
	)
}
