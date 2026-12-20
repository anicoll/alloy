package main

import "fmt"

func seq(n int) func(func(int, string) bool) {
	return func(yield func(int, string) bool) {
		defer fmt.Println("seq done")
		for i := 0; i < n; i++ {
			if !yield(i, fmt.Sprint("v", i)) {
				fmt.Println("stopped at", i)
				return
			}
		}
	}
}

func find() int {
	for i, s := range seq(5) {
		if i == 2 {
			return len(s) + i
		}
	}
	return -1
}

func main() {
	for i, s := range seq(4) {
		if i == 1 {
			continue
		}
		if i == 3 {
			break
		}
		fmt.Println(i, s)
	}
	fmt.Println(find())
	cnt := 0
	mk := func() func(func(int) bool) { cnt++; return func(y func(int) bool) { y(1); y(2) } }
	for v := range mk() {
		fmt.Println(v)
	}
	fmt.Println("mk calls", cnt)
	ch := make(chan int, 3)
	ch <- 1; ch <- 2; ch <- 3
	close(ch)
	for v := range ch {
		fmt.Println("ch", v)
	}
	gen := func() chan int { cnt++; c := make(chan int, 2); c <- 8; c <- 9; close(c); return c }
	for v := range gen() {
		fmt.Println("gen", v)
	}
	fmt.Println("cnt", cnt)
	var nilm map[string]int
	for range nilm { fmt.Println("never") }
	out := make(chan int)
	go func() { for i := range 3 { out <- i }; close(out) }()
	t := 0
	for v := range out { t += v }
	fmt.Println("t", t)
}
