// Package delivery implements delivery orders attached to sales: dispatch,
// rider assignment and fee tracking.
package delivery

import "mauzo/internal/core/authz"

// Delivery permissions.
const (
	PermOrderView   = "delivery.order.view"
	PermOrderManage = "delivery.order.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermOrderView, Module: "delivery", Description: "View delivery orders"},
		authz.Permission{Code: PermOrderManage, Module: "delivery", Description: "Create and update delivery orders"},
	)
}
