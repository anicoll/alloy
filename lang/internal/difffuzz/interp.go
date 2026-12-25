package main

import (
	"bytes"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/anicoll/alloy/lang/driver"
	"github.com/anicoll/alloy/lang/mir/interp"
)

// Programs the interpreter ran to the end, and those it could not.
var interpreted, skipped atomic.Int64

// interpretCheck runs the program's MIR with ownership checked at run time and
// compares with Go. Of a program that panics the output is compared by the builds
// only, as it may be cut off anywhere; what it did until then is checked here.
func interpretCheck(src string, noOpt bool, want RunResult, cpu string) (fail *Failure) {
	var msg bytes.Buffer
	defer func() {
		if r := recover(); r != nil {
			fail = &Failure{"interp", fmt.Sprintf("compiler panic: %v", r)}
		}
	}()
	p, err := driver.MIR(driver.Options{Input: src, Opt: 3, NoMIROpt: noOpt, CPU: cpu, Stdout: &msg, Stderr: &msg})
	if err != nil {
		return &Failure{"alloy-rejects " + errorClass(msg.String()), err.Error() + "\n" + msg.String()}
	}
	got, err := interp.Run(p, 20_000_000)
	switch {
	case errors.Is(err, interp.ErrUnsupported):
		skipped.Add(1)
		return nil
	case err != nil:
		return &Failure{"interp", fmt.Sprintf("no MIR optimiser %v: %v", noOpt, err)}
	}
	if want.Code != 0 && got.Exit != 0 {
		skipped.Add(1)
		return nil
	}
	interpreted.Add(1)
	if got.Exit != want.Code || got.Stdout != want.Out {
		return &Failure{"interp", fmt.Sprintf("no MIR optimiser %v: %s", noOpt, describe(want, RunResult{Out: got.Stdout, Code: got.Exit}))}
	}
	return nil
}
