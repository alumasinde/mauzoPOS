package etims

import (
	"context"
	"strings"
	"time"
)

// DeviceViews lists every visible branch with its device (configured or not).
func (s *Service) DeviceViews(ctx context.Context, tenantID uint64, visible []uint64) ([]DeviceView, error) {
	branches, err := s.repo.Branches(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	devices, err := s.repo.Devices(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byBranch := map[uint64]Device{}
	for _, d := range devices {
		byBranch[d.BranchID] = d
	}
	out := []DeviceView{}
	for _, b := range branches {
		if visible != nil && !contains(visible, b.ID) {
			continue
		}
		if d, ok := byBranch[b.ID]; ok {
			out = append(out, toView(d))
			continue
		}
		out = append(out, DeviceView{BranchID: b.PublicID, BranchName: b.Name, Environment: EnvSandbox,
			BhfID: "00", Status: "unconfigured"})
	}
	return out, nil
}

// Check is one readiness item.
type Check struct {
	Key    string       `json:"key"`
	OK     bool         `json:"ok"`
	Label  string       `json:"label"`
	Detail string       `json:"detail,omitempty"`
	Count  int          `json:"count,omitempty"`
	Sample []ProductGap `json:"sample,omitempty"`
}

// Readiness is what still stands between the shop and compliant invoices.
type Readiness struct {
	Ready  bool    `json:"ready"`
	Checks []Check `json:"checks"`
}

// Readiness checks the business profile, devices and catalog.
func (s *Service) Readiness(ctx context.Context, tenantID uint64) (Readiness, error) {
	var checks []Check
	pin, err := s.repo.TenantPIN(ctx, tenantID)
	if err != nil {
		return Readiness{}, err
	}
	pin = strings.ToUpper(strings.TrimSpace(pin))
	checks = append(checks, Check{Key: "business_pin", OK: kraPIN.MatchString(pin),
		Label: "Business KRA PIN on the business profile", Detail: pin})
	devices, err := s.repo.Devices(ctx, tenantID)
	if err != nil {
		return Readiness{}, err
	}
	active, enabled, mismatch := 0, 0, ""
	for _, d := range devices {
		if d.Status == DeviceActive && len(d.CmcKey) > 0 {
			active++
		}
		if d.Enabled {
			enabled++
		}
		if pin != "" && d.TIN != pin {
			mismatch = d.BranchName
		}
	}
	checks = append(checks,
		Check{Key: "device", OK: active > 0, Label: "A branch device initialised with KRA", Count: active},
		Check{Key: "enabled", OK: enabled > 0, Label: "Invoice submission switched on", Count: enabled},
	)
	if mismatch != "" {
		checks = append(checks, Check{Key: "pin_match", OK: false,
			Label: "Device PIN matches the business PIN", Detail: mismatch})
	}
	classes, err := s.repo.ItemClassCount(ctx)
	if err != nil {
		return Readiness{}, err
	}
	checks = append(checks, Check{Key: "codes", OK: classes > 0,
		Label: "KRA item classifications downloaded", Count: classes})
	noTax, nTax, err := s.repo.UnclassifiedProducts(ctx, tenantID, "tax", 10)
	if err != nil {
		return Readiness{}, err
	}
	checks = append(checks, Check{Key: "tax_codes", OK: nTax == 0,
		Label: "Every product has a tax type (A-E)", Count: nTax, Sample: noTax})
	noCls, nCls, err := s.repo.UnclassifiedProducts(ctx, tenantID, "item_class", 10)
	if err != nil {
		return Readiness{}, err
	}
	checks = append(checks, Check{Key: "item_classes", OK: nCls == 0,
		Label: "Every product has a KRA item classification", Count: nCls, Sample: noCls})
	ready := true
	for _, c := range checks {
		ready = ready && c.OK
	}
	return Readiness{Ready: ready, Checks: checks}, nil
}

// SweepTenant sends one tenant's queues now.
func (s *Service) SweepTenant(ctx context.Context, tenantID uint64) error {
	devices, err := s.repo.Devices(ctx, tenantID)
	if err != nil {
		return err
	}
	for _, d := range devices {
		if !d.canSend() {
			continue
		}
		if err := s.repo.Sweep(ctx, d); err != nil {
			return err
		}
		if _, err := s.withDeviceLock(ctx, d.ID, 5*time.Second, func() error {
			_, perr := s.process(ctx, d.ID, s.now().Add(25*time.Second), 0)
			return perr
		}); err != nil {
			return err
		}
	}
	return nil
}

// SendTenantSoon processes a tenant's queues in the background.
func (s *Service) SendTenantSoon(tenantID uint64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := s.SweepTenant(ctx, tenantID); err != nil {
			s.log.Warn("etims: send", "tenant", tenantID, "err", err)
		}
	}()
}
