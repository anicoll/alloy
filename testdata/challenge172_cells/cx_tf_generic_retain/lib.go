// cx_tf_generic_retain: a generic function calls put through its type parameter; with the
// test file the method set of sink has its own put, which keeps b.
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

func feed[S interface{ put(v []byte) int }](s S, v []byte) int { return s.put(v) }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		total += feed(sink{}, b)
	}
	return total
}
