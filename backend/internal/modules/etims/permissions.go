// Package etims integrates KRA eTIMS through an Online Sales Control Unit
// (OSCU): one device per branch, initialised with KRA; every sale, refund and
// void becomes a fiscal invoice (credit notes for the latter two) sent in
// order with gap-free invoice numbers; KRA's signature, internal data and
// verification link are printed on the receipt.
package etims

import "mauzo/internal/core/authz"

// Permissions.
const (
	PermDeviceManage = "etims.device.manage"
	PermInvoiceView  = "etims.invoice.view"
	PermInvoiceRetry = "etims.invoice.retry"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermDeviceManage, Module: "etims", Description: "Set up and initialise eTIMS devices", Sensitive: true},
		authz.Permission{Code: PermInvoiceView, Module: "etims", Description: "View eTIMS invoices and their KRA status"},
		authz.Permission{Code: PermInvoiceRetry, Module: "etims", Description: "Resend invoices KRA refused"},
	)
}
