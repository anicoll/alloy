package main

func consume(p []byte) {
	println(p[0])
}

// The inference checker proposes the terminal (consume) release for
// this plain transfer. The independent frontend instead proposes a
// scope-end release in launch, which the shadow/model semantics
// catches as racing the spawned reader—so integration must downgrade
// this candidate fail-closed.
func launch() {
	b := make([]byte, 4)
	b[0] = 7
	go consume(b)
}

func main() {
	launch()
}
