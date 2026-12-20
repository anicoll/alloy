package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, c := range b {
		t += int(c)
	}
	return t
}

func f(items []string) int {
	total := 0
	for _, it := range items {
		var line []byte
		line = append(line, it...)
		line = append(line, '|')
		buf := make([]byte, len(line))
		copy(buf, line)
		total += sum(buf) + sum(line)
	}
	return total
}

func main() { fmt.Println(f([]string{"ab", "cde", ""})) }
