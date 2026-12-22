package main

import (
	"fmt"

	"example.com/nx/nx_g_lib_unseen_sink/lib"
)

type keeper struct{ all [][]byte }

func (k *keeper) Put(b []byte) { k.all = append(k.all, b) }

func main() {
	k := &keeper{}
	lib.Each([]string{"abcdefgh", "ijk", "l"}, k)
	for _, b := range k.all {
		fmt.Println(string(b))
	}
}
