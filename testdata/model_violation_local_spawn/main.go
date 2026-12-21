package main

func consume(p []byte) {
	println(p[0])
}

// The inference checker proposes the terminal (consume) release for
// this plain transfer. The independent model consumes that plan
// (#117 B3) instead of its own scope-end release in launch, which
// would race the spawned reader: the site is model_checked.
func launch() {
	b := make([]byte, 4)
	b[0] = 7
	go consume(b)
}

func main() {
	launch()
}
