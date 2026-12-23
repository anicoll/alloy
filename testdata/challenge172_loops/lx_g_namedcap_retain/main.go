// lx_g_namedcap_retain: a method on a named slice type reads the capacity.
package main

import "fmt"

type text []byte

func (t text) roomy() bool { return cap(t) > 32 }

func main() {
	rows := []string{"a row that is certainly longer than thirty-two bytes", "ab", "cd"}
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		fmt.Println(text(buf).roomy())
	}
}
