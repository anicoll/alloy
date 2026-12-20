package main

/*
static int twice(int x) { return 2 * x; }
*/
import "C"

import "fmt"

func f(msgs []string) int {
	t := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(C.twice(C.int(c)))
		}
	}
	return t
}

func main() { fmt.Println(f([]string{"a", "bb"})) }
