// ux_growth_plain_safe: control: the simplest documented shape.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(rows []string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		total = total*3 + tally(buf)
	}
	return total
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
