// Package service names what a program can use of the system. A dependency may
// use only what the alloy.mod of the program allows it (docs/PACKAGES.md).
package service

import (
	"slices"
	"strings"
)

// All are the services, in the order they are written in.
var All = []string{"files", "net", "exec", "env", "clock", "random", "stdio", "process"}

// AllowLine is the line of alloy.mod that allows a module services.
func AllowLine(module string, services []string) string {
	var in []string
	for _, s := range All {
		if slices.Contains(services, s) {
			in = append(in, s)
		}
	}
	return "allow " + module + " " + strings.Join(in, " ")
}

// List writes names as "a, b and c".
func List(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}
