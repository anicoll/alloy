//go:build nxkeep

package main

import "fmt"

var seen [][]byte

func note(b []byte) { seen = append(seen, b) }

func report() {
	for _, b := range seen {
		fmt.Println("kept", show(b))
	}
}
