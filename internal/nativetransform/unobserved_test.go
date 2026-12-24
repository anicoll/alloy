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
		"switch_clause":     {"switch {\ndefault:\nch <- 0\n}", false},
		"type_switch":       {"switch x.(type) {\ncase int:\nch <- 0\n}", false},
		"select_clause":     {"select {\ndefault:\nch <- 0\n}", false},
		"labeled":           {"L:\nfor {\nch <- 0\nbreak L\n}", false},
		"nested_in_if":      {"if n == 0 {\nswitch {\ndefault:\nn++\n}\n}", false},
		"nested_in_lit":     {"func() {\nswitch {\ndefault:\nn++\n}\n}()", false},
		"if_init":           {"if ch <- 0; true {\n}", true},
		"for_post":          {"for i := 0; i < 1; ch <- i {\ni++\n}", true},
		"condition":         {"if b[0] == 0 {\n}", true},
		"case_expression":   {"switch {\ncase b[0] == 0:\n}", true},
		"range_operand":     {"for range m[0] {\n}", true},
		"var_value":         {"var y = b[0]\n_ = y", true},
		"select_send":       {"select {\ncase ch <- int(b[0]):\n}", true},
		"select_target":     {"select {\ncase n = <-ch:\ncase m[0][0] = <-make(chan byte):\n}", true},
		"empty_clauses":     {"switch n {\ncase 1:\ndefault:\n}", false},
		"literal_clauses":   {"switch n {\ncase 1:\nreturn\n}", false},
		"empty_labeled":     {"L:\nfor {\nbreak L\n}", false},
		"plain_loop":        {"for i := 0; i < len(b); i++ {\n}", false},
		"plain_condition":   {"if n > 0 && x != nil {\n}", false},
		"plain_range":       {"for range b[1:] {\n}", false},
		"simple_statements": {"ch <- 0\ngo func() {\nb[0] = 1\n}()", false},

		// A literal inside a compound statement is instrumented once.
		"double_send":   {"if n == 0 {\nfunc() {\nch <- 0\n}()\n}", false},
		"double_recv":   {"for n < 1 {\ngo func() {\n<-ch\n}()\n}", false},
		"double_close":  {"{\ndefer func() {\nclose(ch)\n}()\n}", false},
		"double_lock":   {"if n == 0 {\nfunc() {\nmu.Lock()\n}()\n}", false},
		"double_done":   {"for range 2 {\ngo func() {\nwg.Done()\n}()\n}", false},
		"double_range":  {"if n == 0 {\nfunc() {\nfor range ch {\n}\n}()\n}", false},
		"double_nested": {"func() {\nif n == 0 {\nfunc() {\nch <- 0\n}()\n}\n}()", false},
		"once_send":     {"func() {\nch <- 0\n}()", false},
		"header_call":   {"if func() bool {\nch <- 0\nreturn true\n}() {\n}", true},
		"double_quiet":  {"if n == 0 {\nfunc() {\nn++\n}()\n}", false},
		// Assignment targets and slice bounds of a range are not observed.
		"range_index_key":   {"for b[0] = range 3 {\n}", true},
		"range_index_value": {"for n, b[0] = range b {\n}", true},
		"range_ident_key":   {"for n = range 3 {\n}", false},
		"range_low_bound":   {"for range b[m[0][0]:] {\n}", true},
		"range_high_bound":  {"for range b[:int(b[0])] {\n}", true},
		"range_plain_bound": {"for range b[n:len(b)] {\n}", false},
	} {
		t.Run(name, func(t *testing.T) {
			src := fmt.Sprintf("package main\nimport \"sync\"\nfunc main() {\nn := 0\nvar x any\nb := make([]byte, 1)\nm := [][]byte{b}\nch := make(chan int, 2)\nvar mu sync.Mutex\nvar wg sync.WaitGroup\n%s\n_, _, _, _, _, _, _ = n, x, b, m, ch, &mu, &wg\n}\n", c.body)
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
