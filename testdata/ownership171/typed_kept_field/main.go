// The record ends with the iteration, but a callee keeps a slice field's
// storage. The record may be reused; the field's array may not.
package main

import (
	"encoding/json"
	"fmt"
)

type rec struct {
	Name string
	Xs   []int
}

var kept [][]int

func keep(xs []int) { kept = append(kept, xs) }

func main() {
	for _, in := range []string{`{"Xs":[1,2]}`, `{"Xs":[3,4]}`, `{"Xs":[5]}`} {
		var r rec
		if err := json.Unmarshal([]byte(in), &r); err != nil {
			panic(err)
		}
		keep(r.Xs)
	}
	fmt.Println(kept)
}
