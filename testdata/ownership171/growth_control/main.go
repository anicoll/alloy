// The positive control: the grown buffer is only read within its iteration.
package main

import "fmt"

func sum(b []byte) (n int) {
	for _, x := range b {
		n += int(x)
	}
	return n
}

func main() {
	var log []byte
	total := 0
	for i := range 4 {
		var b []byte
		for j := range i * 3 {
			b = append(b, byte('a'+j))
		}
		b = append(b, "|"...)
		if i == 2 {
			b = append(b, '!')
		}
		log = append(log, b...)
		total = total*3 + sum(b) + len(b)
	}
	fmt.Println(string(log), total)
}
