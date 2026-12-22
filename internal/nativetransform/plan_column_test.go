package nativetransform

import (
	"strings"
	"testing"
)

// A slot or generation plan names one statement. Another statement on the same
// line must not take it (#121).
func TestSlotAndAppendPlansBindByColumn(t *testing.T) {
	src := []byte(`package main

var c [2][]byte

func main() {
	var local [2]int
	var a, b []int
	c[0] = nil; local[1] = 2
	a = append(a, 1); b = append(b, 2)
	_, _, _ = local, a, b
}
`)
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Slots = []PlannedSlot{{File: "m.go", Line: 8, Col: 3, Root: "c", RetirePrevious: true}}
	opts.Appends = []PlannedAppend{{File: "m.go", Line: 9, Col: 30, RetirePrevious: true}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	if n := strings.Count(code, "SlotReplace("); n != 1 {
		t.Errorf("SlotReplace calls = %d, want 1 (the planned store only):\n%s", n, code)
	}
	if n := strings.Count(code, "RetireIfReplaced("); n != 1 || !strings.Contains(code, "RetireIfReplaced(__alloy_app2, b,") {
		t.Errorf("want one retirement, of b:\n%s", code)
	}

	// A plan without a column is not a statement identity.
	opts.Slots[0].Col, opts.Appends[0].Col = 0, 0
	code = string(Transform(src, opts).Code)
	if strings.Contains(code, "SlotReplace(") || strings.Contains(code, "RetireIfReplaced(") {
		t.Errorf("a column-less plan bound a statement:\n%s", code)
	}
}
