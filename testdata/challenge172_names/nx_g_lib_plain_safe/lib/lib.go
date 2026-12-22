// nx_g_lib_plain_safe: the library calls nothing from outside, so an unseen caller changes nothing.
// Analysed: ./nx_g_lib_plain_safe/lib. Run: ./nx_g_lib_plain_safe/app.
// Package lib sums grown rows.
package lib

// Sum adds the bytes of every row.
func Sum(rows []string) int {
	t := 0
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		buf = append(buf, 1)
		t = t*2 + tally(buf) + len(buf)
	}
	return t
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}
