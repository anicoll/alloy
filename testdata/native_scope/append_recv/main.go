package main

import "fmt"

func main() {
	ch := make(chan []int, 1)
	ch <- []int{1}
	select {
	case s := <-ch:
		s = append(s, 2)
		fmt.Println(s)
	}
}
