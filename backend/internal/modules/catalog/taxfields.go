package catalog

import (
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"mauzo/pkg/taxcalc"
)

var (
	itemClassRe = regexp.MustCompile(`^[0-9]{2,10}$`)
	unitCodeRe  = regexp.MustCompile(`^[A-Z0-9]{1,5}$`)
	countryRe   = regexp.MustCompile(`^[A-Z]{2}$`)
)

// applyTaxFields validates the tax type and eTIMS attributes of a request.
// A tax type sets the product's VAT rate to that type's statutory default
// (tax.RefreshProductRates keeps it on the rate in force afterwards), so the
// till always prices with the classification.
func applyTaxFields(p *Product, req ProductRequest, fields map[string]any) {
	norm := func(v *string) *string {
		if v == nil {
			return nil
		}
		s := strings.ToUpper(strings.TrimSpace(*v))
		return &s
	}
	if c := norm(req.TaxCode); c != nil {
		switch {
		case *c == "":
			p.TaxCode = nil
		case !taxcalc.Valid(*c):
			fields["tax_code"] = "must be A (exempt), B (16%), C (zero-rated), D (non-VAT) or E (8%)"
		default:
			p.TaxCode = c
			switch {
			case *c == taxcalc.CodeNonVAT:
				p.VatRate = nil // no VAT line at all
			case !taxcalc.Charges(*c):
				z := decimal.Zero
				p.VatRate = &z
			default:
				r := taxcalc.DefaultRates[*c]
				p.VatRate = &r
			}
		}
	}
	set := func(key string, in *string, re *regexp.Regexp, msg string, dst **string) {
		v := norm(in)
		if v == nil {
			return
		}
		if *v == "" {
			*dst = nil
			return
		}
		if !re.MatchString(*v) {
			fields[key] = msg
			return
		}
		*dst = v
	}
	set("etims_item_class", req.EtimsItemClass, itemClassRe, "KRA item classification codes are digits", &p.EtimsItemClass)
	set("etims_pkg_unit", req.EtimsPkgUnit, unitCodeRe, "use a KRA packaging unit code (e.g. NT)", &p.EtimsPkgUnit)
	set("etims_qty_unit", req.EtimsQtyUnit, unitCodeRe, "use a KRA quantity unit code (e.g. U, KG)", &p.EtimsQtyUnit)
	set("origin_country", req.OriginCountry, countryRe, "use a 2-letter country code (e.g. KE)", &p.OriginCountry)
	if req.MinAge != nil {
		switch {
		case *req.MinAge < 0 || *req.MinAge > 120:
			fields["min_age"] = "must be between 0 and 120"
		case *req.MinAge == 0:
			p.MinAge = nil
		default:
			v := *req.MinAge
			p.MinAge = &v
		}
	}
}

// keepTaxFields carries stored tax/eTIMS values over when an update leaves
// them out (nil), so older clients and imports without those columns never
// wipe a classification.
func keepTaxFields(p *Product, existing Product, req ProductRequest) {
	if req.TaxCode == nil {
		p.TaxCode = existing.TaxCode
		if existing.TaxCode != nil && strings.TrimSpace(req.VatRate) == "" {
			p.VatRate = existing.VatRate
		}
	}
	if req.EtimsItemClass == nil {
		p.EtimsItemClass = existing.EtimsItemClass
	}
	if req.EtimsPkgUnit == nil {
		p.EtimsPkgUnit = existing.EtimsPkgUnit
	}
	if req.EtimsQtyUnit == nil {
		p.EtimsQtyUnit = existing.EtimsQtyUnit
	}
	if req.OriginCountry == nil {
		p.OriginCountry = existing.OriginCountry
	}
	if req.MinAge == nil {
		p.MinAge = existing.MinAge
	}
}
