// lx_t_subslice_retain: a middle window of each slice is kept.
package main

import "fmt"

type rec struct{ name string }

func main() {
	var windows [][]rec
	for i, n := range []int{4, 5, 4} {
		items := make([]rec, n)
		for j := range items {
			items[j].name = fmt.Sprint(i, j)
		}
		windows = append(windows, items[1:3:3])
	}
	fmt.Println(windows)
}
