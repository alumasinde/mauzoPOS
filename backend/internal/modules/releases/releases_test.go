package releases

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0}, {"1.2.10", "1.2.9", 1}, {"1.10.0", "1.9.9", 1}, {"2.0.0", "10.0.0", -1},
		{"1.2.0-beta.1", "1.2.0", -1}, {"1.2.0", "1.2.0-beta.1", 1}, {"v1.0.0", "1.0.0", 0},
		{"1.2.0-beta.1", "1.2.0-beta.2", -1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if parse("dev").ok || parse("1.2").ok {
		t.Fatal("unversioned builds must not parse")
	}
}
