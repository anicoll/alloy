// Package driver runs the compiler's phases and the C toolchain.
package driver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/anicoll/alloy/codegen"
	"github.com/anicoll/alloy/mir"
)

// Options of one compiler run.
type Options struct {
	Input string // a .alloy file or a package directory
	Out   string // executable, or file for --emit; "" chooses
	Opt   int    // 0..3
	CPU   string // "native", "baseline" or a name
	Debug bool
	Emit  string // "", ast, hir, mir, mir-opt, llvm, asm
	Time  bool
	// Sanitize builds the program and runtime with "address" or "thread"
	// sanitizer; "" is off.
	Sanitize string
	// PGO is "collect", or where a program built so has written its profile.
	PGO string
	// NoMIROpt skips Alloy's own optimiser, to tell its bugs from codegen's.
	NoMIROpt bool
	// noVersion leaves loops without their copy, for tests of the other passes.
	noVersion bool
	// NoLTO links the runtime as ordinary objects, which builds faster.
	NoLTO bool
	// Target is "", or os[/arch] as in target.Parse. Empty means the
	// clang target for build, run and test, and the host for check.
	Target string

	running    bool     // the program is run and thrown away
	keep       bool     // Lends wants the program, with all of the package's functions
	tests      bool     // include _test.alloy files and replace main
	testNames  []string // filled in by the frontend when tests is set
	benchNames []string
	link       []string // the C libraries, filled in by the frontend

	Stdout, Stderr io.Writer
}

// ErrDiagnostics means the program had errors, which have been printed.
var ErrDiagnostics = errors.New("errors in program")

type timer struct {
	on   bool
	w    io.Writer
	last time.Time
}

func (t *timer) phase(name string) {
	if t.on {
		fmt.Fprintf(t.w, "%-10s %8.1f ms\n", name, float64(time.Since(t.last).Microseconds())/1000)
	}
	t.last = time.Now()
}

// emitText writes a textual artefact to Out, or to standard output if that is "" or "-".
func (o *Options) emitText(b []byte) error {
	if o.Out != "" && o.Out != "-" {
		return os.WriteFile(o.Out, b, 0o644)
	}
	_, err := o.Stdout.Write(b)
	return err
}

// DefaultOutput names the executable after the input.
func DefaultOutput(input string) string {
	abs, err := filepath.Abs(input)
	if err != nil {
		abs = input
	}
	name := strings.TrimSuffix(filepath.Base(abs), ".alloy")
	if fi, err := os.Stat(name); err == nil && fi.IsDir() {
		name += ".out"
	}
	return name
}

// Build compiles Input to an executable, or prints what Emit asks for.
func Build(o Options) error {
	t := &timer{on: o.Time, w: o.Stderr, last: time.Now()}
	p, err := frontend(&o, t, stageAll)
	if err != nil || p == nil {
		return err
	}
	return backend(&o, t, p)
}

// Check reports the errors in a program or library without building it, also in
// functions that nothing calls.
func Check(o Options) error {
	t := &timer{on: o.Time, w: o.Stderr, last: time.Now()}
	_, err := frontend(&o, t, stageCheck)
	return err
}

func backend(o *Options, t *timer, p *mir.Program) error {
	var objs []string
	var target codegen.Options
	tc, tcErr := newToolchain(*o)
	if tcErr == nil {
		if err := checkBuildTarget(o, tc); err != nil {
			return err
		}
		if objs, target, tcErr = tc.prepare(); tcErr != nil && o.Emit != "llvm" {
			return tcErr
		}
		t.phase("runtime")
	} else if o.Target != "" {
		// Even with no toolchain (an --emit that needs none), an
		// explicit -target another system's clang would refuse is
		// an error here, not a silent emit for the wrong system.
		if probed, err := probeClangTarget(*o); err == nil {
			if parsed, perr := ResolveTarget(o.Target); perr == nil {
				if err := targetMismatch(*o, parsed, probed); err != nil {
					return err
				}
			}
		}
		if o.Emit != "llvm" {
			return tcErr
		}
	} else if o.Emit != "llvm" {
		return tcErr
	}
	target.Sanitize = o.Sanitize
	// Line tables cost nothing at run time; assembly and IR stay readable
	// without them.
	target.Debug = o.Debug
	target.Lines = o.Debug || o.Emit == "" && tc.os == "linux" // for addTrace
	var ir bytes.Buffer
	if err := codegen.Emit(p, target, &ir); err != nil {
		return err
	}
	t.phase("codegen")
	if o.Emit == "llvm" {
		return o.emitText(ir.Bytes())
	}
	dir, err := os.MkdirTemp("", "alloyc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ll := filepath.Join(dir, "program.ll")
	if err := os.WriteFile(ll, ir.Bytes(), 0o644); err != nil {
		return err
	}
	if o.Emit == "asm" {
		s := filepath.Join(dir, "program.s")
		if err := tc.asm(ll, s); err != nil {
			return err
		}
		b, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		return o.emitText(b)
	}
	out := o.Out
	if out == "" {
		out = DefaultOutput(o.Input)
	}
	pgo, err := tc.pgoArgs(o.PGO, out, dir)
	if err != nil {
		return err
	}
	entry := ""
	// Those also depend on gcc, on the profile, and on the library's file.
	if o.Sanitize == "" && o.PGO == "" && len(o.link) == 0 {
		entry = programCache(objs, tc.linkArgs(), ir.Bytes())
	}
	if fetch(entry, out, o.running) {
		t.phase("cached")
		return nil
	}
	tc.cLibs = o.link
	err = tc.link(ll, objs, out, pgo)
	t.phase("clang")
	if err == nil {
		store(entry, out)
	}
	return err
}

// Run builds Input and runs it with args, returning its exit status.
func Run(o Options, args []string) (int, error) {
	dir, err := os.MkdirTemp("", "alloyc-run-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(dir)
	o.Out, o.Emit = filepath.Join(dir, "program"), ""
	o.running = true
	if err := Build(o); err != nil {
		return 1, err
	}
	cmd := exec.Command(o.Out, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, o.Stdout, o.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			fmt.Fprintln(o.Stderr, "alloyc: program killed:", ws.Signal())
			return 128 + int(ws.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// MIR compiles Input as far as Alloy's own IR, with ownership checked and drops
// placed, and optimised unless NoMIROpt. It is what mir/interp runs.
func MIR(o Options) (*mir.Program, error) {
	return frontend(&o, &timer{last: time.Now()}, stageAll)
}
