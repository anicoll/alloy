package main

import (
	"fmt"

	"example.com/nx/nx_internal_package/internal/lib"
)

type keeper struct{ all [][]byte }

func (k *keeper) Put(b []byte) { k.all = append(k.all, b) }

func main() {
	k := &keeper{}
	lib.Each([]int{3, 3, 2}, k)
	for _, b := range k.all {
		fmt.Println(string(b))
	}
}
