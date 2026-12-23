// cx_growth_ends_retain: a struct holds both pointers and one field is overwritten by the other.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var shelf [3][]byte

type ends struct{ near, far *[]byte }

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var tmp []byte
	p := ends{near: &tmp, far: &shelf[1]}
	if i == 0 {
		p.near = p.far
	}
	*p.near = v
	total += tally(*p.near)
	return total
}

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += stash(buf, i)
	}
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
