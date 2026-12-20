package main

import "fmt"

func main() {
	var ps []*byte
	for i := 0; i < 3; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		p := &(buf[0])
		ps = append(ps, p)
	}
	for _, p := range ps {
		fmt.Println(*p)
	}
}
