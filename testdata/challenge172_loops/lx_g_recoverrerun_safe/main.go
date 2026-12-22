// lx_g_recoverrerun_safe: an index panic abandons the loop, and the next call
// starts from an empty buffer.
package main

import "fmt"

func run(rows []string, k int) (s string) {
	defer func() {
		if e := recover(); e != nil {
			s += fmt.Sprint(e)
		}
	}()
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		s += string(buf[k]) + " "
	}
	return s
}

func main() {
	fmt.Println(run([]string{"abcdef", "gh", "ijk"}, 3))
	fmt.Println(run([]string{"abcdef", "gh", "ijk"}, 1))
}
