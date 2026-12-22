//go:build !nxkeep

package main

import "fmt"

var seen int

func note(b []byte) { seen += len(b) }

func report() { fmt.Println("dropped", seen) }
