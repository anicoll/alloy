// Package mid lies between app and base.
package mid

import "example.com/cx_tf_xpkgdepth_retain/base"

// Mid gets Touch from base.Quiet.
type Mid struct{ base.Quiet }
