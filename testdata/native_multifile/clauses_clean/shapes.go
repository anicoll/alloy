package main

type box struct{ size int }

func sum(size []byte) int {
	n := 0
	for i := range size {
		n += int(size[i])
	}
	return n
}
