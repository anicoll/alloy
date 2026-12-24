// yx_t_twice_safe: two calls to one callee that only reads the record.
package main

import "fmt"

type visit struct {
	page string
	refs []*int
}

func score(v *visit, w int) int { return len(v.page)*w + len(v.refs) }

func run(pages []string) int {
	total := 0
	for _, p := range pages {
		v := &visit{}
		v.page = p
		v.refs = append(v.refs, &total)
		first := score(v, 1)
		second := score(v, 100)
		total += first + second
	}
	return total
}

func main() { fmt.Println(run([]string{"ann", "bo", "cyd", "dora"})) }
