package main

func percent(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 1000 * weigh(items)
		load(items, i)
		if first == nil {
			total++
		}
		total = total*3 + weigh(items)
	}
	return total
}
