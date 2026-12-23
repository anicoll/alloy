// cx_tf_method_retain: run calls the promoted quiet.put; the test file declares put on
// sink itself, which keeps its argument.
package lib

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type quiet struct{}

func (quiet) put(v []byte) int { return tally(v) }

type sink struct{ quiet }

func run(sizes []int) int {
	total := 0
	var s sink
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += s.put(b)
	}
	return total
}
