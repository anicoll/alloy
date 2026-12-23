package main

//line loop [x].go:30:1
func one(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 1000 * tally(b)
		fill(b, byte('a'+i))
		if i == 0 {
			held = b
		}
		total = total*3 + tally(b)
	}
	return total
}
