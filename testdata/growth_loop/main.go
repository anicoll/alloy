package main

import "fmt"

func checksum(b []byte) int {
	t := 0
	for i, c := range b {
		t += int(c) * (i%5 + 1)
	}
	return t + len(b)
}

// record builds one line per item in a buffer that only lives for the
// iteration.
func record(items [][]string) []int {
	var out []int
	for _, it := range items {
		var line []byte
		for _, f := range it {
			line = append(line, f...)
			line = append(line, '|')
		}
		out = append(out, checksum(line))
	}
	return out
}

// keep stores the buffer, so it must stay an ordinary allocation.
var kept [][]byte

func keep(items [][]string) int {
	for _, it := range items {
		var line []byte
		for _, f := range it {
			line = append(line, f...)
		}
		kept = append(kept, line)
	}
	return len(kept)
}

func main() {
	items := [][]string{{"a", "bb"}, {}, {"ccc", "d", "ee"}, {"f"}}
	fmt.Println(record(items), keep(items))
}
