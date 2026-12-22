//go:build extra

package main

var first []byte

func look(b []byte) {
	if first == nil {
		first = b
	}
}

func seen() string { return string(first[:4]) }
