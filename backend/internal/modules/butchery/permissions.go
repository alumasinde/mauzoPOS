// Package butchery implements the carcass register: a whole carcass or side
// is booked in with its weight and cost, then broken down into sellable cuts.
// Each breakdown posts stock out of the carcass product and into the cut
// products inside one transaction, so yield (kg out vs kg in) and cost
// recovery stay auditable.
package butchery

import "mauzo/internal/core/authz"

// Butchery permissions.
const (
	PermCarcassView   = "butchery.carcass.view"
	PermCarcassManage = "butchery.carcass.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermCarcassView, Module: "butchery", Description: "View carcasses and breakdowns"},
		authz.Permission{Code: PermCarcassManage, Module: "butchery", Description: "Register carcasses and record breakdowns"},
	)
}
