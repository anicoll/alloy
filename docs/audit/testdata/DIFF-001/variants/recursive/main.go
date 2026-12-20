package main

import (
	"fmt"
	"sync"
)

var sum int
var _ sync.Mutex

func use(v byte) { sum = sum*31 + int(v) }

func f(b []byte, i int) byte {
	use(b[0])
	if i > 0 {
		return f(b, i-1)
	}
	return b[1]
}
func main() {
	b := make([]byte, 8)
	b[0] = 3
	use(f(b, 2))
	fmt.Println(sum)
}
