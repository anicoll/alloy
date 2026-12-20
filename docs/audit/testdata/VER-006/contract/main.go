package main

import "bytes"

var sum int

func main() {
	b := make([]byte, 4)
	b[0] = 7
	buf := bytes.NewBuffer(b[:1])
	sum += int(buf.Bytes()[0])
	if sum != 7 {
		panic(sum)
	}
}
