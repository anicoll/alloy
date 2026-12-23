// lx_t_pointergrid_retain: a slice of pointers is a row of a longer-lived
// grid.
package main

import "fmt"

type cell struct{ v string }

func main() {
	grid := make([][]*cell, 3)
	for i := range grid {
		row := make([]*cell, 4-i)
		for j := range row {
			row[j] = &cell{fmt.Sprint(i, j)}
		}
		grid[i] = row
	}
	for _, row := range grid {
		for _, c := range row {
			fmt.Print(c.v, " ")
		}
	}
	fmt.Println()
}
