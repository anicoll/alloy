package main

import "repro_arch001_same/sub"

var total int

func local() {
	b := make([]byte, 4)
	b[0] = 1
	total += int(b[0])
}

func main() {
	local()
	sub.Run()
	println(total)
}
