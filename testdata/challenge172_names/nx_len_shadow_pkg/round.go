package main

func len(s string) int {
	n := 0
	for range s {
		n++
	}
	return (n + 7) &^ 7
}
