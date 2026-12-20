package main

import "fmt"

func main() {
	s := []int{1, 2, 3}
	for i, v := range s {
		if i == 0 {
			s = append(s, 99)
			s[1] = 50
		}
		fmt.Println(i, v, len(s))
	}
	m := map[int]int{1: 1}
	n := 0
	for k := range m {
		delete(m, k)
		n++
	}
	fmt.Println("n", n, len(m))
	ms := map[string]int{"a": 1, "b": 2, "c": 3}
	sum := 0
	for _, v := range ms {
		sum += v
	}
	fmt.Println(sum)
	for i := range 3 {
		fmt.Println("int", i)
	}
	str := "héllo"
	for i, r := range str {
		fmt.Println(i, string(r))
	}
	var cnt int
	f := func() []int { cnt++; return []int{4, 5} }
	for _, v := range f() {
		fmt.Println(v)
	}
	fmt.Println("calls", cnt)
}
