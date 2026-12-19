package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// A header for the original storage is read after the append, so the
// replaced generation is NOT dead. The analysis must not plan its
// retirement; a plan that does is wrong and is caught at the read.
func main() {
	data := make([]byte, 12)
	original := data[:10]
	data = append(data, 1, 2, 3)
	fmt.Println(sum(original) + sum(data))
}
