package check

import "github.com/anicoll/alloy/ast"

// testingFormat maps the formatting methods of testing.T and testing.B to the
// plain ones.
// Like the fmt functions they are expanded here, because the language has no
// way to write them.
var testingFormat = map[string]string{"Errorf": "Error", "Fatalf": "Fatal", "Logf": "Log", "Skipf": "Skip"}

// testingCall expands t.Errorf(format, args...) into t.Error of the formatted
// text. ok is false when the call is something else.
func (f *fn) testingCall(o *opd, name string, args []arg, pos ast.Pos) (*opd, bool) {
	plain := testingFormat[name]
	if plain == "" || o.t == nil {
		return nil, false
	}
	t := o.t
	for f.canDeref(t) {
		t = t.Elem
	}
	if s := f.c.ts(t); s != "testing.T" && s != "testing.B" {
		return nil, false
	}
	msg := f.fmtCall("Sprintf", args, pos)
	if msg.isBad(f.c) {
		return msg, true
	}
	return f.callMethod(o, plain, []arg{{o: msg}}, nil, pos), true
}
