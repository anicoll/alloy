// gx_growth_plain_safe: a plain growing buffer, no generics anywhere.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

func run(rows [][]string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total = total*3 + tally(buf)
	}
	return total
}

func main() {
	fmt.Println(run(rows))
}
