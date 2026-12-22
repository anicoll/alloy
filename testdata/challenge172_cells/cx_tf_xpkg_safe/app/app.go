// cx_tf_xpkg_safe: app.Run calls base.Sink.Put; the test of package base recompiles app
// against base with its test file, whose new method Hold nobody calls.
package app

import "example.com/cx_tf_xpkg_safe/base"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func Run(rows [][]string) int {
	total := 0
	var s base.Sink
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += s.Put(buf) - tally(buf)/2
	}
	return total
}
