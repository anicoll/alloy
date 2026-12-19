package main

import "fmt"

// A process-lifetime cache: values can be retained until overwritten
// or process exit, so neither bounded retention nor reclamation
// progress is proved.
var cache = map[string][]byte{}

func put(key string, n int) {
	b := make([]byte, n)
	b[0] = 7
	cache[key] = b
}

func main() {
	put("answer", 4)
	fmt.Println(cache["answer"][0])
}
