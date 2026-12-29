package target

import "testing"

func TestParse(t *testing.T) {
	base := Target{"linux", "amd64"}
	for s, want := range map[string]Target{
		"":             base,
		"linux":        {"linux", "amd64"},
		"darwin":       {"darwin", "amd64"},
		"amd64":        {"linux", "amd64"},
		"arm64":        {"linux", "arm64"},
		"linux/amd64":  {"linux", "amd64"},
		"linux/arm64":  {"linux", "arm64"},
		"darwin/amd64": {"darwin", "amd64"},
		"darwin/arm64": {"darwin", "arm64"},
		"linux/":       {"linux", "amd64"},
		"/arm64":       {"linux", "arm64"},
	} {
		got, err := Parse(s, base)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"windows", "plan9", "linux/windows", "plan9/amd64", "amd64/linux", "linux/amd64/arm64", "linux-amd64", "/", "linux//arm64"} {
		if got, err := Parse(s, base); err == nil {
			t.Errorf("Parse(%q) = %v, want error", s, got)
		}
	}
	if got := (Target{}).String(); got != "" {
		t.Errorf("zero String = %q", got)
	}
	if got := (Target{"linux", "arm64"}).String(); got != "linux/arm64" {
		t.Errorf("String = %q", got)
	}
}

func TestConstraintOf(t *testing.T) {
	type want struct {
		c    Constraint
		test bool
	}
	for name, w := range map[string]want{
		"a.alloy":                  {Constraint{}, false},
		"a_linux.alloy":            {Constraint{"linux", ""}, false},
		"a_darwin.alloy":           {Constraint{"darwin", ""}, false},
		"a_amd64.alloy":            {Constraint{"", "amd64"}, false},
		"a_arm64.alloy":            {Constraint{"", "arm64"}, false},
		"a_linux_amd64.alloy":      {Constraint{"linux", "amd64"}, false},
		"a_linux_arm64.alloy":      {Constraint{"linux", "arm64"}, false},
		"a_darwin_amd64.alloy":     {Constraint{"darwin", "amd64"}, false},
		"a_darwin_arm64.alloy":     {Constraint{"darwin", "arm64"}, false},
		"a_linux_test.alloy":       {Constraint{"linux", ""}, true},
		"a_linux_arm64_test.alloy": {Constraint{"linux", "arm64"}, true},
		"a_test.alloy":             {Constraint{}, true},
		"a_windows.alloy":          {Constraint{}, false},
		"a_amd64_linux.alloy":      {Constraint{"linux", "amd64"}, false},
		"a_arm64_darwin.alloy":     {Constraint{"darwin", "arm64"}, false},
		"_test.alloy":              {Constraint{}, true},
		"_linux.alloy":             {Constraint{}, false},
		"a.txt":                    {Constraint{}, false},
		"dir/a_darwin.alloy":       {Constraint{"darwin", ""}, false},
	} {
		c, test := ConstraintOf(name)
		if c != w.c || test != w.test {
			t.Errorf("ConstraintOf(%q) = %v, %v; want %v, %v", name, c, test, w.c, w.test)
		}
	}
}

func TestMatchesAndSource(t *testing.T) {
	linuxArm := Target{"linux", "arm64"}
	lin := Constraint{"linux", ""}
	dar := Constraint{"darwin", ""}
	arm := Constraint{"", "arm64"}
	la := Constraint{"linux", "amd64"}
	anyC := Constraint{}
	if !lin.Matches(linuxArm) || dar.Matches(linuxArm) || !arm.Matches(linuxArm) || la.Matches(linuxArm) || !anyC.Matches(linuxArm) {
		t.Error("Matches")
	}
	for _, c := range []struct {
		c    Constraint
		want string
	}{
		{Constraint{}, ""}, {Constraint{"linux", ""}, "linux"}, {Constraint{"", "arm64"}, "arm64"}, {Constraint{"linux", "arm64"}, "linux/arm64"},
	} {
		if c.c.Label() != c.want {
			t.Errorf("Label %v = %q, want %q", c.c, c.c.Label(), c.want)
		}
	}
	if !Source("a_darwin.alloy", nil, false) || !Source("a_linux_test.alloy", nil, true) || Source("a_linux_test.alloy", nil, false) {
		t.Error("Source with nil target")
	}
	if !Source("a_linux.alloy", &linuxArm, false) || Source("a_darwin.alloy", &linuxArm, false) || Source("a_linux_test.alloy", &linuxArm, false) || !Source("a_linux_test.alloy", &linuxArm, true) || Source("a.txt", &linuxArm, true) {
		t.Error("Source with target")
	}
	if !IsTest("x_test.alloy") || IsTest("x.alloy") || !IsTest("_test.alloy") || !IsSource("x.alloy", false) || IsSource("x_test.alloy", false) || !IsSource("x_test.alloy", true) || IsSource("x.txt", true) {
		t.Error("IsTest/IsSource")
	}
	if Source("_test.alloy", &linuxArm, false) || !Source("_test.alloy", &linuxArm, true) || !Source("_linux.alloy", &linuxArm, false) || IsTest("_linux.alloy") {
		t.Error("bare _test.alloy is a test; bare _linux.alloy is ordinary source")
	}
}
