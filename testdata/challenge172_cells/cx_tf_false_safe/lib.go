// cx_tf_false_safe: the branch that keeps the grown buffer is off by a constant spelled
// false; the test file declares the constant false with its usual value.
package lib

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

const keepFirst = false

var kept []byte

func note(v []byte) int {
	if keepFirst && len(kept) == 0 {
		kept = v
	}
	return tally(v)
}

func run(rows [][]string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += note(buf)
	}
	return total*100000 + tally(kept)
}
