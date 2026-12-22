// sx_arrayrow_retain: row is a copy of one inner array and keeps the headers
// of its slots.
package main

import "fmt"

var grid [2][2][]byte

func set(r, c int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	grid[r][c] = d
}

func main() {
	set(1, 0, []byte("ul"))
	set(1, 1, []byte("ur"))
	row := grid[1]
	set(1, 1, []byte("##"))
	fmt.Println(string(row[0]), string(row[1]), string(grid[1][1]))
}
