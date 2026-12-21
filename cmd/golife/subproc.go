package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// buildStepTimeout bounds `go mod tidy` and `go build` of instrumented code.
// It is separate from the run timeout so a slow build is not mistaken for a
// hang in the target.
const buildStepTimeout = 5 * time.Minute

// killGrace is how long the pipes may stay open after the process group has
// been killed before Wait gives up on them.
const killGrace = 2 * time.Second

// procResult is the outcome of a bounded subprocess. Only Completed means the
// child ran to the end by itself; a deadline kill or any start/wait failure is
// not completion.
type procResult struct {
	Output   []byte
	Err      error // nil only when the child exited with status 0
	TimedOut bool  // the deadline fired and the process group was killed
	Started  bool
}

// Completed reports whether the child started and exited on its own (with any
// exit status) rather than being killed by the deadline.
func (r procResult) Completed() bool {
	if !r.Started || r.TimedOut {
		return false
	}
	var ee *exec.ExitError
	if r.Err == nil {
		return true
	}
	return errors.As(r.Err, &ee) && ee.Exited()
}

// runBounded runs name with args in dir under a deadline. The child leads its
// own process group and the whole group is killed on expiry, so grandchildren
// (for example the program started by `go run`) cannot outlive golife.
func runBounded(dir string, timeout time.Duration, name string, args ...string) procResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = killGrace
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		return procResult{Err: err}
	}
	err := cmd.Wait()
	// Reap any group member that is still alive (the child may have exited
	// leaving descendants behind).
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	res := procResult{Output: buf.Bytes(), Err: err, Started: true}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
	}
	return res
}
