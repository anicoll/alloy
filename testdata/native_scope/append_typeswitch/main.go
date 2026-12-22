package main

import "fmt"

func main() {
	var x any = []int{1}
	switch v := x.(type) {
	case []int:
		v = append(v, 2)
		fmt.Println(v)
	}
}
