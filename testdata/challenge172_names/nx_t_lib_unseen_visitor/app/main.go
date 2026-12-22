package main

import (
	"fmt"

	"example.com/nx/nx_t_lib_unseen_visitor/lib"
)

type keeper struct{ all []*lib.Rec }

func (k *keeper) See(r *lib.Rec) { k.all = append(k.all, r.Self) }

func main() {
	k := &keeper{}
	lib.Each(3, k)
	for _, r := range k.all {
		fmt.Println(r.N)
	}
}
