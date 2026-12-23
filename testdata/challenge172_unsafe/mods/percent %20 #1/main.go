package main

import "fmt"

var first *rec

func main() {
	sizes := []int{5, 3, 4, 5}
	fmt.Println(spaced(sizes), first.n)
	fmt.Println(percent(sizes), under(sizes), first.n)
}
