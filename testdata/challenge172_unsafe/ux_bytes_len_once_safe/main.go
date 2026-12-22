// ux_bytes_len_once_safe: the length expression moves a cursor; running it
// twice, or not at all, changes the later lengths.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type script struct {
	at    int
	sizes []int
}

func (s *script) next() int {
	v := s.sizes[s.at%len(s.sizes)]
	s.at++
	return v
}

func run(sizes []int) int {
	total := 0
	sc := &script{sizes: sizes}
	for i := range len(sizes) - 1 {
		b := make([]byte, sc.next())
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{50, 20, 70, 10, 60}))
}
