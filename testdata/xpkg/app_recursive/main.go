package main

import (
	retain "example.com/processor_retain"
	"example.com/storage"
)

// process: a recursive callee group that passes the argument along.
func process(n int) int {
	data := storage.Build(n)
	return retain.Recurse(data, 3)
}

func main() { println(process(8)) }
