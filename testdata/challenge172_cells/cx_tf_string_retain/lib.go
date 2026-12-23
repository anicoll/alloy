// cx_tf_string_retain: run keeps string(b), a copy; the test file declares type string
// []byte, which makes the conversion share the buffer.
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
	var first string
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		if i == 0 {
			first = string(b)
		}
		total += tally(b)
	}
	return total*100000 + int(first[0]) + int(first[len(first)-1])
}
