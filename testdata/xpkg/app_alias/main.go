package main

import (
	ok "example.com/processor_ok"
	"example.com/storage"
)

// process: First returns an alias of the allocation; the alias is only read.
func process(n int) int {
	data := storage.Build(n)
	head := storage.First(data)
	return ok.Consume(head)
}

func main() { println(process(8)) }
