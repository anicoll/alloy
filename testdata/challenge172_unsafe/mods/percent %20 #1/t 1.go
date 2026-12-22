package main

func spaced(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 1000 * weigh(items)
		load(items, i)
		if first == nil {
			first = &items[1]
		}
		total = total*3 + weigh(items)
	}
	return total
}
