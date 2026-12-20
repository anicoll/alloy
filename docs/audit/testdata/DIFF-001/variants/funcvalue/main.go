package main

import (
	"fmt"
	"sync"
)

var sum int
var _ sync.Mutex

func use(v byte) { sum = sum*31 + int(v) }

func gen[T any](x []T) T { return x[0] }
func main() {
	b := make([]byte, 8)
	b[0] = 3
	fn := gen[byte]
	use(b[0])
	use(fn(b))
	fmt.Println(sum)
}
