// id_instances_retain: a generic loop with a method constraint; a second
// instance keeps the buffer.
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

type sink interface{ take(b []byte) int }

type drop struct{}

func (drop) take(b []byte) int { return tally(b) }

type keep struct{ first *[]byte }

func (k keep) take(b []byte) int {
	if *k.first == nil {
		*k.first = b
	}
	return tally(b)
}

func each[S sink](s S, sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += s.take(b)
	}
	return total
}

func main() {
	sizes := []int{6, 5, 6}
	fmt.Println(each(drop{}, sizes))
	var first []byte
	fmt.Println(each(keep{&first}, sizes))
	fmt.Println(string(first))
}
