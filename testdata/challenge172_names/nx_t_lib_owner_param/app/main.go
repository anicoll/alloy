package main

import (
	"fmt"

	"example.com/nx/nx_t_lib_owner_param/lib"
)

func main() {
	lib.Try()
	o := &lib.Owner{}
	lib.Fill(3, o)
	fmt.Println(o.First.N)
}
