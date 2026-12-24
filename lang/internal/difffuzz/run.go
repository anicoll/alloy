package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/anicoll/alloy/lang/driver"
)

// Result of running one build of a program.
type RunResult struct {
	Out  string
	Code int
	Kind string // of the panic
}

func panicKind(stderr string) string {
	i := strings.Index(stderr, "panic: ")
	if i < 0 {
		return ""
	}
	m, _, _ := strings.Cut(stderr[i+7:], "\n")
	switch {
	case strings.Contains(m, "slice bounds") || strings.Contains(m, "slice index"):
		return "slice"
	case strings.Contains(m, "index out of range"):
		return "index"
	case strings.Contains(m, "divide by zero") || strings.Contains(m, "division by zero"):
		return "divide"
	case strings.Contains(m, "boom"):
		return "boom"
	}
	return m
}

func execute(bin string) RunResult {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	var out, errOut limited
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	r := RunResult{Out: out.b.String(), Kind: panicKind(errOut.b.String())}
	if cmd.ProcessState != nil {
		r.Code = cmd.ProcessState.ExitCode()
		if r.Code < 0 {
			r.Kind = cmd.ProcessState.String()
		}
	} else if err != nil {
		r.Code, r.Kind = -1, err.Error()
	}
	if ctx.Err() != nil {
		r.Kind = "timeout"
	}
	return r
}

type limited struct{ b bytes.Buffer }

func (l *limited) Write(p []byte) (int, error) {
	if l.b.Len()+len(p) > 1<<22 {
		return 0, errors.New("too much output")
	}
	return l.b.Write(p)
}

// Config is what one program is compared under.
type Config struct {
	Opts []int
	// NoMIROpt also builds without Alloy's own optimiser.
	NoMIROpt bool
	CPU      string
	// NoLTO skips link-time optimisation of the runtime, for speed.
	NoLTO bool
	// Interp also runs the program in the MIR interpreter.
	Interp bool
}

// buildAlloy compiles a file in this process; a compiler panic is an error.
func buildAlloy(src, out string, opt int, noMIR, noLTO bool, cpu string) (err error) {
	var msg bytes.Buffer
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("compiler panic: %v\n%s", r, debug.Stack())
		}
	}()
	e := driver.Build(driver.Options{Input: src, Out: out, Opt: opt, NoMIROpt: noMIR, NoLTO: noLTO, CPU: cpu, Stdout: &msg, Stderr: &msg})
	if e != nil {
		return fmt.Errorf("%v\n%s", e, msg.String())
	}
	return nil
}

// Failure says how the builds of a program disagree.
type Failure struct {
	Class  string // go-rejects, alloy-rejects, differs
	Detail string
}

// Compare builds and runs a program in dir.
func Compare(p *Program, dir string, c Config) *Failure {
	gosrc := p.Source(true)
	asrc := p.Source(false)
	gofile, afile := filepath.Join(dir, "main.go"), filepath.Join(dir, "main.alloy")
	os.WriteFile(gofile, []byte(gosrc), 0o644)
	os.WriteFile(afile, []byte(asrc), 0o644)
	gobin := filepath.Join(dir, "gobin")
	cmd := exec.Command("go", "build", "-gcflags=-e", "-o", gobin, gofile)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return &Failure{"go-rejects", string(out)}
	}
	want := execute(gobin)
	if want.Kind == "timeout" {
		return nil
	}
	if c.Interp {
		for _, noOpt := range []bool{true, false} {
			if f := interpretCheck(afile, noOpt, want, c.CPU); f != nil {
				return f
			}
		}
	}
	type variant struct {
		name  string
		opt   int
		noMIR bool
	}
	var vs []variant
	for _, o := range c.Opts {
		vs = append(vs, variant{fmt.Sprintf("O%d", o), o, false})
	}
	if c.NoMIROpt {
		vs = append(vs, variant{"nomir", 3, true})
	}
	var bad []string
	for _, v := range vs {
		bin := filepath.Join(dir, "a"+v.name)
		if err := buildAlloy(afile, bin, v.opt, v.noMIR, c.NoLTO, c.CPU); err != nil {
			return &Failure{"alloy-rejects " + errorClass(err.Error()), v.name + ": " + err.Error()}
		}
		got := execute(bin)
		if got != want {
			bad = append(bad, fmt.Sprintf("%s: %s", v.name, describe(want, got)))
		}
	}
	if len(bad) > 0 {
		return &Failure{"differs", strings.Join(bad, "\n")}
	}
	return nil
}

func describe(want, got RunResult) string {
	s := fmt.Sprintf("exit %d %q, Go %d %q", got.Code, got.Kind, want.Code, want.Kind)
	a, b := strings.Split(got.Out, "\n"), strings.Split(want.Out, "\n")
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := "<end>", "<end>"
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return s + fmt.Sprintf("; line %d: got %.300q want %.300q", i+1, x, y)
		}
	}
	return s
}

var names = regexp.MustCompile(`\b[a-z]{1,2}[0-9]+\b|[0-9]+|"[^"]*"`)

// errorClass is the first error without its place and names, so that the
// shrinker keeps the same mistake.
func errorClass(msg string) string {
	_, m, ok := strings.Cut(msg, "error: ")
	if _, after, again := strings.Cut(m, "error: "); ok && again && strings.HasPrefix(m, "errors in program") {
		m = after
	}
	m, _, _ = strings.Cut(m, "\n")
	return names.ReplaceAllString(m, "_")
}

func pretty(src string) string {
	if b, err := format.Source([]byte(src)); err == nil {
		return string(b)
	}
	return src
}
