package pos

import (
	"testing"
	"time"
)

// A discount/price approval outlives a slow payment; other approvals stay
// short.
func TestGrantTTL(t *testing.T) {
	if ttlFor(PermDiscountOverride) < 15*time.Minute || ttlFor(PermPriceOverride) < 15*time.Minute {
		t.Fatal("sale approvals expire too soon")
	}
	if ttlFor(PermSupervisorAuthorize) != grantTTL || ttlFor(PermReceiptReprint) != grantTTL {
		t.Fatal("other approvals should keep the short life")
	}
}

// The sale consumes a discount-override grant; a grant minted for another
// permission (what the till used to request) is refused — the reason the
// supervisor flow used to fail at payment.
func TestSaleGrantPermission(t *testing.T) {
	s := &Service{grants: map[string]grant{}}
	d := Device{TenantID: 7}
	s.grants["ok"] = grant{tenantID: 7, userID: 3, permission: PermDiscountOverride, expires: time.Now().Add(ttlFor(PermDiscountOverride))}
	s.grants["wrong"] = grant{tenantID: 7, userID: 3, permission: PermSupervisorAuthorize, expires: time.Now().Add(grantTTL)}
	if id, err := s.ConsumeGrant(d, "ok", permOfflineSupervisor); err != nil || id == nil || *id != 3 {
		t.Fatalf("discount grant: %v %v", id, err)
	}
	if _, err := s.ConsumeGrant(d, "ok", permOfflineSupervisor); err == nil {
		t.Fatal("grant reused")
	}
	if _, err := s.ConsumeGrant(d, "wrong", permOfflineSupervisor); err == nil {
		t.Fatal("grant for another permission accepted")
	}
}
