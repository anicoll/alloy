// One member is captured by a closure that runs after the loop.
package main

import "fmt"

func main() {
	var later []func() string
	n := 0
	for i := range 3 {
		x := make([]byte, i+2)
		y := make([]byte, i+2)
		x[0] = byte('a' + i)
		copy(y, x)
		later = append(later, func() string { return string(y[:1]) })
		n += int(x[0])
	}
	for _, f := range later {
		fmt.Print(f())
	}
	fmt.Println(n)
}
