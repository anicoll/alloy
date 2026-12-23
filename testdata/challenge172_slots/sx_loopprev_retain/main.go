// sx_loopprev_retain: prev is assigned from the slot at the end of each
// iteration and read after the put of the next one.
package main

import "fmt"

type stream struct {
	win [1][]byte
}

func main() {
	var s stream
	var prev []byte
	for _, w := range []string{"aaaa", "abba", "abc", "abd"} {
		v := []byte(w)
		d := make([]byte, len(v))
		copy(d, v)
		s.win[0] = d
		same := 0
		for same < len(prev) && same < len(w) && prev[same] == w[same] {
			same++
		}
		fmt.Print(same, " ")
		prev = s.win[0]
	}
	fmt.Println(string(prev))
}
