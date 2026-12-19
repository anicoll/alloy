package main

import "fmt"

func process() int {
	data := make([]byte, 64)
	data[0] = 1
	sub := data[8:16]
	sub[0] = 2
	fmt.Println(sub[0])
	total := 0
	for i := 0; i < 1000; i++ {
		total += i
	}
	return total
}

func main() {
	fmt.Println(process())
}
