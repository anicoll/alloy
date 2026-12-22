package nativetransform

import (
	"fmt"
	"testing"
)

func TestUnobservedCodeIsAGap(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		gap  bool
	}{
		"switch_clause":     {"switch {\ndefault:\nch <- 0\n}", true},
		"type_switch":       {"switch x.(type) {\ncase int:\nch <- 0\n}", true},
		"select_clause":     {"select {\ndefault:\nch <- 0\n}", true},
		"labeled":           {"L:\nfor {\nch <- 0\nbreak L\n}", true},
		"nested_in_if":      {"if n == 0 {\nswitch {\ndefault:\nn++\n}\n}", true},
		"nested_in_lit":     {"func() {\nswitch {\ndefault:\nn++\n}\n}()", true},
		"if_init":           {"if ch <- 0; true {\n}", true},
		"for_post":          {"for i := 0; i < 1; ch <- i {\ni++\n}", true},
		"condition":         {"if b[0] == 0 {\n}", true},
		"case_expression":   {"switch {\ncase b[0] == 0:\n}", true},
		"range_operand":     {"for range m[0] {\n}", true},
		"var_value":         {"var y = b[0]\n_ = y", true},
		"empty_clauses":     {"switch n {\ncase 1:\ndefault:\n}", false},
		"literal_clauses":   {"switch n {\ncase 1:\nreturn\n}", false},
		"empty_labeled":     {"L:\nfor {\nbreak L\n}", false},
		"plain_loop":        {"for i := 0; i < len(b); i++ {\n}", false},
		"plain_condition":   {"if n > 0 && x != nil {\n}", false},
		"plain_range":       {"for range b[1:] {\n}", false},
		"simple_statements": {"ch <- 0\ngo func() {\nb[0] = 1\n}()", false},
	} {
		t.Run(name, func(t *testing.T) {
			src := fmt.Sprintf("package main\nfunc main() {\nn := 0\nvar x any\nb := make([]byte, 1)\nm := [][]byte{b}\nch := make(chan int, 2)\n%s\n_, _, _, _, _ = n, x, b, m, ch\n}\n", c.body)
			res := Transform([]byte(src), DefaultOptions())
			if len(res.Errors) > 0 {
				t.Fatal(res.Errors)
			}
			if got := res.Unobserved > 0; got != c.gap {
				t.Errorf("gap = %v, want %v: %q", got, c.gap, res.Unsupported)
			}
		})
	}
}

func TestPackageLevelFuncLitIsAGap(t *testing.T) {
	res := Transform([]byte("package main\nvar ch = make(chan int, 1)\nvar f = func() { ch <- 0 }\nfunc main() { f() }\n"), DefaultOptions())
	if res.Unobserved != 1 {
		t.Errorf("gaps: %q", res.Unsupported)
	}
}
