// sx_rotate_retain: a history shift moves the newest header one slot down
// before the newest slot is replaced.
package main

import "fmt"

var recent [3][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	recent[i] = d
}

func push(s string) {
	recent[2] = recent[1]
	recent[1] = recent[0]
	put(0, []byte(s))
}

func main() {
	for _, s := range []string{"mon", "tue", "wed", "thu"} {
		push(s)
	}
	fmt.Println(string(recent[0]), string(recent[1]), string(recent[2]))
}
