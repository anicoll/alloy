// nx_g_line_safe: two functions claim one position and neither keeps its slice.
package main

import "fmt"

func count(rows []string) (t int) {
	for _, row := range rows {
//line grow.y:8:1
		var buf []byte
		buf = append(buf, row...)
		t = t*10 + len(buf)
	}
	return t
}

func sum(rows []string) (t int) {
	for _, row := range rows {
//line grow.y:8:1
		var buf []byte
		buf = append(buf, row...)
		t = t*2 + tally(buf)
	}
	return t
}

func main() {
	rows := []string{"abc", "de", "f"}
	fmt.Println(count(rows), sum(rows))
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}
