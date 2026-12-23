// lx_r_negativesecond_safe: the second length is negative in round 1, after
// the first member has been made.
package main

import "fmt"

func run(sizes []int) (n int, msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	for _, s := range sizes {
		a := make([]byte, 3)
		a[0]++
		n += int(a[0])
		b := make([]byte, s)
		n += 10 * len(b)
	}
	return
}

func main() { fmt.Println(run([]int{2, -2, 4})) }
