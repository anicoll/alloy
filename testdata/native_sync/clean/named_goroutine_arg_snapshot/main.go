package main

// Go evaluates the arguments of a go statement in the parent at the spawn.
// The parent reslices b immediately afterwards, so a later evaluation of b
// would start one byte further on and see 0 instead of 7. The sizes are
// rewritten by the clean-fixture test, so the check does not depend on them.

func check(b []byte, fin chan struct{}) {
	if b[0] != 7 {
		panic("argument not evaluated at the go statement")
	}
	close(fin)
}

func main() {
	b := make([]byte, 64)
	b[0] = 7
	fin := make(chan struct{})
	go check(b, fin)
	b = b[1:]
	<-fin
}
