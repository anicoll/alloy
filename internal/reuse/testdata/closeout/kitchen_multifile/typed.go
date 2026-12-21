package main

// Typed: a confined record and a confined typed slice.
func Typed(msgs []string) int {
	total := 0
	for _, m := range msgs {
		r := &Record{}
		decode(r, m)
		total += use(r)
		items := make([]Record, len(m))
		for i := range items {
			decode(&items[i], m[i:i+1])
		}
		for i := range items {
			total += use(&items[i])
		}
	}
	return total
}
