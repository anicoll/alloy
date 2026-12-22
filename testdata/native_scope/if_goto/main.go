package main

import "fmt"

func main() {
	done := make(chan int, 1)
	n := 0
	if true {
		if n == 0 {
			goto end
		}
		go func() { done <- 1 }()
	end:
		fmt.Println("ok")
	}
}
