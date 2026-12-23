package main

import "fmt"

var kept []byte

func main() {
	rows := []string{"twelve bytes", "bytes twelve", "12"}
	fmt.Println(equals(rows))
	fmt.Println(string(kept))
	fmt.Println(under(rows), spaced(rows))
}
