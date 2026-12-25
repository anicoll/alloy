// Package alloy embeds the C runtime for the compiler driver. It lives here
// because a directory with .c files can't itself be a Go package without cgo.
package alloy

import "embed"

//go:embed runtime
var Runtime embed.FS
