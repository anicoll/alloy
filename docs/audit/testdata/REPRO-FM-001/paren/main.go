package main

import "fmt"

func main() {
	var ptrs []*byte
	for i := 0; i < 3; i++ {
		row := make([]byte, 2)
		row[1] = byte('A' + i)
		ptrs = append(ptrs, &(row[1]))
	}
	for _, p := range ptrs {
		fmt.Print(string(*p))
	}
	fmt.Println()
}
