// lx_t_negativelength_safe: a negative element count panics with the runtime's
// message after two good rounds.
package main

import "fmt"

func run(sizes []int) (t int, msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	for _, n := range sizes {
		row := make([]*int, n)
		for j := range row {
			if row[j] == nil {
				t++
			}
			row[j] = &sizes[0]
		}
	}
	return
}

func main() { fmt.Println(run([]int{3, 4, -1, 2})) }
