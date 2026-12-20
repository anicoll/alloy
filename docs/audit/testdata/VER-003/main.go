package main

import "fmt"
var sum int
func use(v byte) { sum += int(v) }
type S struct{ p []byte }
func read(p []byte) { use(p[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 3
	read(b)
	fmt.Println(sum)
}
