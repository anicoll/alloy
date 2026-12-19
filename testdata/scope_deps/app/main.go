package main

import "example.com/dep"

func main() {
	b := dep.Build(8)
	println(dep.Sum(b))
}
