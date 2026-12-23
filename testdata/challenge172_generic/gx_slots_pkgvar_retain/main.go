// gx_slots_pkgvar_retain: a package variable of slots is initialised from a call.
package main

import "fmt"

var banner = []byte("first value")

func build() (t [4][]byte) {
	t[0] = banner
	return t
}

var tablePkgvar = build()

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	tablePkgvar[i] = d
}

func main() {
	put(0, []byte("second"))
	fmt.Println(string(banner), string(tablePkgvar[0]))
}
