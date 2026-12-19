package coverage

import "testing"

func TestSSAClosureNamesMatchProfileClosureNames(t *testing.T) {
	cases := [][2]string{
		{"example.com/p.init$34", "example.com/p.init.func34"},
		{"example.com/p.Parse$1", "example.com/p.Parse.func1"},
		{"example.com/p.Parse$1$2", "example.com/p.Parse.func1.2"},
		{"example.com/p.(*T).Run$3", "example.com/p.(*T).Run.func3"},
		{"main.main$1", "main.main.func1"},
	}
	for _, c := range cases {
		if a, b := normalizeFunction(c[0]), normalizeFunction(c[1]); a != b {
			t.Errorf("normalize(%q) = %q, normalize(%q) = %q; want equal", c[0], a, c[1], b)
		}
	}
	// A closure must not collapse onto its parent.
	if normalizeFunction("example.com/p.Parse$1") == normalizeFunction("example.com/p.Parse") {
		t.Error("closure matched its enclosing function")
	}
}
