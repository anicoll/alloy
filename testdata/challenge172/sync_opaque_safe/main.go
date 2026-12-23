// sync_opaque_safe: a function value chosen at run time does not keep the buffer.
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

var kept [][]byte

var hooks = map[string]func([]byte){
	"count": func(b []byte) { kept = append(kept, nil) },
	"keep":  func(b []byte) { kept = append(kept, b) },
}

func run(hook func([]byte), sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		hook(b)
	}
}

func main() {
	run(hooks["count"], []int{5, 4, 5})
	for _, b := range kept {
		fmt.Println(len(b), string(b))
	}
}
