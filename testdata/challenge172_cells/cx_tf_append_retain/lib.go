// cx_tf_append_retain: run saves the contents of b with the predeclared append; the test
// file declares a function append that returns its source when the destination is empty.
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

func run(sizes []int) int {
	total := 0
	var first []byte
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		if i == 0 {
			first = append(first, b...)
		}
		total += tally(b)
	}
	return total*100000 + tally(first)
}
