// Package loyalty implements points earning and redemption. Customers earn
// points on completed sales (rate from module config) and can tender points
// as a payment method (value from module config).
package loyalty

import "mauzo/internal/core/authz"

// Loyalty permissions.
const (
	PermTxnView   = "loyalty.txn.view"
	PermTxnManage = "loyalty.txn.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermTxnView, Module: "loyalty", Description: "View loyalty balances and transactions"},
		authz.Permission{Code: PermTxnManage, Module: "loyalty", Description: "Adjust loyalty points"},
	)
}
