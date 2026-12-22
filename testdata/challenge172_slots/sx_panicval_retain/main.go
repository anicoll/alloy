// sx_panicval_retain: the panic value is the old header, recovered in a caller
// that puts before it reads.
package main

import "fmt"

var errs [2][]byte

func fail(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	errs[i] = d
}

func check() {
	if len(errs[1]) > 0 {
		panic(errs[1])
	}
}

func main() {
	fail(1, []byte("bad crc"))
	defer func() {
		cause := recover().([]byte)
		fail(1, []byte("retried"))
		fmt.Println(string(cause), string(errs[1]))
	}()
	check()
}
