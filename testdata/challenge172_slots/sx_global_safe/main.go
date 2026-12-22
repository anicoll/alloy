// sx_global_safe: the package variable is the only place that holds the
// values, and lengths are read before the next put.
package main

import "fmt"

var table [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	table[i] = d
}

func main() {
	total := 0
	for _, s := range []string{"eight888", "four", "sixsix", "x"} {
		put(1, []byte(s))
		for _, b := range table[1] {
			total += int(b)
		}
		total += len(table[1])
	}
	fmt.Println(total)
}
