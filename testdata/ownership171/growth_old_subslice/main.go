// A subslice of an earlier generation is read after the buffer has grown.
package main

import "fmt"

func main() {
	out := ""
	for i := range 3 {
		var b []byte
		b = append(b, byte('a'+i))
		old := b[:1]
		b = append(b, "0123456789abcdef0123456789abcdef"...)
		b[0] = '#'
		out += string(old) + string(b[:2])
	}
	fmt.Println(out)
}
