package mid

import "example.com/cx_tf_xpkgdepth_retain/base"

// Kept is the first record.
var Kept *base.Rec

func (m *Mid) Touch(r *base.Rec) int {
	if Kept == nil {
		Kept = r
	}
	return m.Quiet.Touch(r)
}
