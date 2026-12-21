package main

import "fmt"

func consume(p []byte) {
	println(p[0])
}

// The parent reads b after spawning, so the analyser declines: no
// release plan exists and the model falls back to its scope-end
// release in launch, which races the spawned consume. main also calls
// fmt.Println, an unsupported construct in an unrelated function. The
// localised violation must still be reported: unsupported shapes
// elsewhere must not discard it (#92 CC-011).
func launch() {
	b := make([]byte, 4)
	b[0] = 7
	go consume(b)
	_ = b[0]
}

func main() {
	launch()
	fmt.Println("done")
}
