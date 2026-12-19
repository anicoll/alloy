package main

import (
	ok "example.com/processor_ok"
	"example.com/storage"
)

// process: fresh allocation from storage, borrowed by a non-retaining callee.
func process(n int) int {
	data := storage.Build(n)
	return ok.Consume(data)
}

func main() { println(process(8)) }
