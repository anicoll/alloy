package main

import "fmt"

func main() {
	sum := 0
	for i := 0; i < 3; i++ {
		var keep []byte
		{
			b := make([]byte, 64)
			b[0] = byte(i)
			keep = b
		}
		sum += int(keep[0])
	}
	fmt.Println(sum)
}
