package main

import "os"

var kept, cleared []byte

var last *keeper

type keeper struct{ b []byte }

func (k *keeper) take(b []byte) { k.b = b; last = k }

func store(b []byte) { kept = b }

// clear is not the builtin.
func clear(b []byte) { cleared = b }

func quitIf(stop bool) {
	if stop {
		os.Exit(1)
	}
}
