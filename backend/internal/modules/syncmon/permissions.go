package syncmon

import "mauzo/internal/core/authz"

// Offline-sync monitoring permissions. They belong to the terminals module:
// the sync page is part of running POS terminals.
const (
	PermSyncView   = "terminals.sync.view"
	PermSyncManage = "terminals.sync.manage"
)

func init() {
	authz.Define(
		authz.Permission{Code: PermSyncView, Module: "terminals",
			Description: "View offline sync health, conflicts and refused uploads"},
		authz.Permission{Code: PermSyncManage, Module: "terminals",
			Description: "Resolve sync conflicts and retry or dismiss refused uploads", Sensitive: true},
	)
}
