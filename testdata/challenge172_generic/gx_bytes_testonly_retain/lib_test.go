package lib_test

import (
	"fmt"
	"testing"

	"example.com/gxbytestestonly"
)

func TestKeep(t *testing.T) {
	fmt.Println("gx:", lib.Names([]int{6, 4, 5}))
	r := &lib.Batch[[]byte]{}
	run := r.Run
	run([]int{6, 4, 5})
	for _, v := range r.Out {
		fmt.Println("gx:", string(v))
	}
}
