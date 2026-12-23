package main

import (
	"fmt"

	"example.com/nx/nx_r_lib_unseen_sink/lib"
)

type keeper struct{ all [][]byte }

func (k *keeper) Pair(a, b []byte) { k.all = append(k.all, b) }

func main() {
	k := &keeper{}
	lib.Each([]int{3, 3, 2}, k)
	for _, b := range k.all {
		fmt.Println(string(b))
	}
}
