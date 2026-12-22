// cx_tf_xpkgdepth_retain: app embeds mid.Mid, which embeds a type with Touch; the test
// file of mid declares Touch one level higher and keeps the record.
package app

import (
	"example.com/cx_tf_xpkgdepth_retain/base"
	"example.com/cx_tf_xpkgdepth_retain/mid"
)

var shared = &base.Rec{N: 1}

type desk struct{ mid.Mid }

func Run(sizes []int) int {
	total := 0
	var d desk
	for i, n := range sizes {
		r := &base.Rec{N: n + i}
		if i == 0 {
			r.Kid = shared
		}
		total += d.Touch(r)
	}
	return total
}
