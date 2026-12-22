//go:build !extra

package main

var count int

func look(b []byte) { count += len(b) }

func seen() string { return "none" }
