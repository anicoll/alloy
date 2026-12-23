package mid

import "example.com/cx_tf_xpkgdepth_retain/base"

// Kept holds the records of the first round.
var Kept []base.Rec

func (m *Mid) Touch(r []base.Rec) int {
	if Kept == nil {
		Kept = r
	}
	return m.Quiet.Touch(r)
}
