//go:build !unix

package driver

import (
	"errors"
	"syscall"
)

// Test programs only run on Unix systems. This is so that the rest of alloyc
// builds elsewhere.

var ownGroup *syscall.SysProcAttr

func kill(int, syscall.Signal) error { return errors.ErrUnsupported }

func waitStatus(int) (s syscall.WaitStatus) { return s }
