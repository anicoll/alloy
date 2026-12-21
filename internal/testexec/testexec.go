// Package testexec gives tests subprocesses with a deadline, so one hung
// fixture fails that test instead of stalling the whole package until the
// package-level timeout kills it with a goroutine dump.
package testexec

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

const (
	// GoTimeout bounds invocations of the go tool (builds, go run).
	GoTimeout = 5 * time.Minute
	// RunTimeout bounds every other command. The slowest observed fixture
	// run is about 3 s, so this leaves a wide margin without hiding a hang.
	RunTimeout = 2 * time.Minute
)

// Command is exec.Command with a deadline. On expiry the whole process group
// is killed, so a child started by the command cannot outlive it.
func Command(name string, args ...string) *exec.Cmd {
	d := RunTimeout
	if name == "go" {
		d = GoTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		defer cancel()
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
