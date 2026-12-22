// lx_t_pointers_safe: a slice of pointers to outside records, where a missing
// entry must read as nil.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

var table = []*rec{{"a", 1}, {"b", 20}, {"c", 300}}

func pick(ids []int, round int) (hits, misses int) {
	row := ids[round:]
	for _, id := range row {
		hits += id
	}
	return hits, len(row)
}

func main() {
	ids := []int{2, 0, 1, 2}
	t, holes := 0, 0
	for i := 0; i < len(ids); i++ {
		row := make([]*rec, len(ids)-i)
		for j := range row {
			if (i+j)%2 == 0 {
				row[j] = table[ids[j]]
			}
		}
		for _, r := range row {
			if r == nil {
				holes++
			} else {
				t += r.n
			}
		}
	}
	h, m := pick(ids, 1)
	fmt.Println(t, holes, h, m)
}
