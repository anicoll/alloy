//go:build unix

package driver

import "syscall"

// ownGroup starts a program as the leader of a process group.
var ownGroup = &syscall.SysProcAttr{Setpgid: true}

func kill(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }

func waitStatus(x int) syscall.WaitStatus { return syscall.WaitStatus(x) }
