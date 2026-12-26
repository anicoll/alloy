//go:build !unix

package mod

import "os/exec"

// ownGroup does nothing where there are no process groups: git alone is killed.
func ownGroup(*exec.Cmd) {}
