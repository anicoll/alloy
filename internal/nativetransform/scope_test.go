package nativetransform

import (
	"regexp"
	"testing"
)

// Whatever declares a second `b`, the outer b must still be observed after
// that scope ends, and the program must build.
func TestShadowingKeepsOuterNameObserved(t *testing.T) {
	for name, shadow := range map[string]string{
		"block":           "{\nb := make([]byte, 1)\n_ = b\n}",
		"if":              "if one == 1 {\nb := make([]byte, 1)\n_ = b\n}",
		"if_init":         "if b := one; b > 0 {\n}",
		"for_init":        "for b := 0; b < 1; b++ {\n}",
		"range":           "for _, b := range []int{1} {\n_ = b\n}",
		"switch_clause":   "switch {\ndefault:\nb := make([]byte, 1)\n_ = b\n}",
		"switch_init":     "switch b := one; b {\n}",
		"typeswitch":      "switch b := any(one).(type) {\ncase int:\n_ = b\n}",
		"select_recv":     "select {\ncase b := <-ready:\n_ = b\n}",
		"var":             "{\nvar b []byte\n_ = b\n}",
		"var_value":       "{\nvar b = make([]byte, 1)\n_ = b\n}",
		"const":           "{\nconst b = 1\n_ = b\n}",
		"labeled":         "{\nL:\nfor {\nb := 1\n_ = b\nbreak L\n}\n}",
		"param":           "func(b int) {\n_ = b\n}(1)",
		"result":          "_ = func() (b []byte) {\nreturn\n}()",
		"lit_local":       "func() {\nb := []byte{1}\n_ = b\n}()",
		"self_slice":      "{\nb := b[:2]\n_ = b\n}",
		"append":          "{\nb := []byte(nil)\nb = append(b, 1)\n_ = b\n}",
		"nested_two_deep": "{\nb := []byte{1}\n{\nb := []byte{2}\n_ = b\n}\n_ = b\n}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, out := runInstrumented(t, "package main\n\nfunc main() {\none := 1\nready := make(chan int)\nclose(ready)\nb := make([]byte, 4)\n"+
				shadow+"\nlater := b[0] // the outer b\n_, _, _ = one, ready, later\n}\n")
			// The outer allocation is object 1; line numbers vary by shape.
			if !regexp.MustCompile(`ALLOY EVENT: \d+ \d+ access 1 `).MatchString(out) {
				t.Errorf("outer b no longer observed:\n%s", out)
			}
			if regexp.MustCompile(`ALLOY LIFETIME VIOLATION`).MatchString(out) {
				t.Errorf("violation in a correct program:\n%s", out)
			}
		})
	}
}
