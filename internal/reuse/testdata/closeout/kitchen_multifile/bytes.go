package main

// Bytes: two byte buffers (a region cohort) and a growth buffer per iteration.
func Bytes(msgs []string) int {
	total := 0
	for _, m := range msgs {
		a := make([]byte, len(m)+1)
		copy(a, m)
		b := make([]byte, len(m)+2)
		copy(b, m)
		total += consume(a) + consume(b)

		var g []byte
		g = append(g, m...)
		g = append(g, '!')
		total += consume(g)
	}
	return total
}
