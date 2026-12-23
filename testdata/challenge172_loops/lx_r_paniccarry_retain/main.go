// lx_r_paniccarry_retain: the recovered error of round 2 refers to a buffer of
// round 0.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type fault struct{ first []byte }

func run() (got []byte) {
	defer func() {
		if f, ok := recover().(fault); ok {
			got = f.first
		}
	}()
	var f fault
	for i, n := range []int{4, 4, 4} {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, 1)
		fill(b, byte('a'+6*i))
		if f.first == nil {
			f.first = b
		}
		if i == 2 {
			panic(f)
		}
		a[0] = b[0]
	}
	return nil
}

func main() { fmt.Println(string(run())) }
