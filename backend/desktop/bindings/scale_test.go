package bindings

import "testing"

func TestParseWeight(t *testing.T) {
	cases := []struct {
		frame  string
		kg     float64
		stable bool
		ok     bool
	}{
		{"ST,GS,+  1.234 kg", 1.234, true, true},
		{"ST,GS,+  1.234kg", 1.234, true, true},
		{"  0.562 kg\r", 0.562, true, true},
		{"US,NT,-0.002 kg", -0.002, false, true},
		{"US,GS,+ 12.40 kg", 12.40, false, true},
		{"W  1520 g", 1.52, true, true}, // gram frame normalizes
		{"", 0, true, false},
		{"garbage", 0, true, false},
	}
	for _, c := range cases {
		kg, stable, ok := parseWeight(c.frame)
		if ok != c.ok || (ok && (kg != c.kg || stable != c.stable)) {
			t.Fatalf("parseWeight(%q) = %v,%v,%v want %v,%v,%v",
				c.frame, kg, stable, ok, c.kg, c.stable, c.ok)
		}
	}
}
