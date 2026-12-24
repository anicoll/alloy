// yx_n_records_safe: two calls to one callee that only reads a list of records.
package main

import "fmt"

type visit struct {
	page string
	refs *int
}

func score(vs []visit, w int) int {
	t := 0
	for _, v := range vs {
		t += len(v.page) * w
		if v.refs != nil {
			t += *v.refs
		}
	}
	return t
}

func run(pages []string) int {
	total, seven := 0, 7
	for i, p := range pages {
		vs := make([]visit, i+2)
		vs[0].page = p
		if i == 0 {
			vs[1].refs = &seven
		}
		first := score(vs, 1)
		second := score(vs, 100)
		total += first + second
	}
	return total
}

func main() { fmt.Println(run([]string{"ann", "bo", "cyd", "dora"})) }
