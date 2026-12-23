// cx_tf_cell_retain: run stores through the pointer that cell returns; quiet.cell returns
// its argument, the cell method of the test file returns the address of a package
// variable.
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

func (quiet) cell(tmp *[]byte, _ int) *[]byte { return tmp }

type sink struct{ quiet }

func run(sizes []int) int {
	total := 0
	var s sink
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		d := s.cell(&tmp, i)
		*d = b
		total += tally(*d)
	}
	return total
}
