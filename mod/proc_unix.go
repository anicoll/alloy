//go:build unix

package mod

import (
	"os/exec"
	"syscall"
)

// ownGroup starts git in a process group of its own, so that stopping it stops
// its helpers too.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
