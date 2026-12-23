// lx_g_detachedalias_retain: after the doubling append moves the storage, a
// write through the old header must not show in the new one.
package main

import "fmt"

func main() {
	rows := []string{"a first row that is long enough to leave room", "abcdefgh"}
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		old := buf
		buf = append(buf, old...)
		old[0] = '?'
		fmt.Println(string(buf[:3]), string(old[:3]))
	}
}
