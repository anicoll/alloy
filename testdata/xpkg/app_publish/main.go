package main

import (
	retain "example.com/processor_retain"
	"example.com/storage"
)

// process: same shape as app_borrow, but the callee publishes the argument.
func process(n int) int {
	data := storage.Build(n)
	return retain.Consume(data)
}

func main() { println(process(8)) }
