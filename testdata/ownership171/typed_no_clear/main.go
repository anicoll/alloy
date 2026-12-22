// Command typed_no_clear is compiled as Go 1.20, which has no builtin clear.
package main

import "fmt"

type rec struct {
	name *string
	rows []string
}

var shared = "x"

func count(s *string) int {
	if s == nil {
		return 0
	}
	return len(*s)
}

func use(r *rec) int { return count(r.name) + len(r.rows) }

func main() {
	total := 0
	for i := 0; i < 4; i++ {
		rs := make([]rec, i+1)
		rs[0].name = &shared
		r := &rec{name: &shared}
		total += use(&rs[0]) + use(r)
	}
	fmt.Println(total)
}
