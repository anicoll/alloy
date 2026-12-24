package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/anicoll/alloy/lang/driver"
	"github.com/anicoll/alloy/lang/mir/interp"
)

// Stats counts what was tried.
type Stats struct {
	Programs, Accepted, Rejected, Failures int
}

func (s *Stats) add(o Stats) {
	s.Programs += o.Programs
	s.Accepted += o.Accepted
	s.Rejected += o.Rejected
	s.Failures += o.Failures
}

type result struct {
	out, err string
	code     int
}

func execute(bin string, env ...string) result {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = append(os.Environ(), env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	r := result{out: out.String(), err: errOut.String()}
	if cmd.ProcessState != nil {
		r.code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		r.code = -1
	}
	if ctx.Err() != nil {
		r.err += "\n(timed out)"
	}
	return r
}

// build compiles in this process. rejected means the program got diagnostics.
func build(src, out string, opt int, sanitize string) (rejected bool, err error) {
	var msg bytes.Buffer
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("compiler panic: %v\n%s", r, debug.Stack())
		}
	}()
	e := driver.Build(driver.Options{Input: src, Out: out, Opt: opt, CPU: "baseline", Sanitize: sanitize, NoLTO: true, Stdout: &msg, Stderr: &msg})
	if errors.Is(e, driver.ErrDiagnostics) && !strings.Contains(msg.String(), "internal") {
		return true, errors.New(msg.String())
	}
	if e != nil {
		return false, fmt.Errorf("%v\n%s", e, msg.String())
	}
	return false, nil
}

// interpret runs the program's MIR with ownership checked.
func interpret(src string, noOpt bool) (res interp.Result, err error) {
	var msg bytes.Buffer
	p, err := driver.MIR(driver.Options{Input: src, Opt: 3, NoMIROpt: noOpt, CPU: "baseline", Stdout: &msg, Stderr: &msg})
	if err != nil {
		return res, fmt.Errorf("%v\n%s", err, msg.String())
	}
	return interp.Run(p, 3_000_000)
}

// split takes the drop lines out of the output.
func split(out string) (lines, drops []string) {
	for _, l := range strings.SplitAfter(out, "\n") {
		if strings.HasPrefix(l, "drop ") {
			drops = append(drops, l)
		} else if l != "" {
			lines = append(lines, l)
		}
	}
	slices.Sort(drops)
	return
}

var sanitizerReport = regexp.MustCompile(`(AddressSanitizer|LeakSanitizer|ThreadSanitizer|UndefinedBehaviorSanitizer)`)

// memoryFault says what a run did that no program may, or "".
func memoryFault(r result) string {
	if strings.Contains(r.err, "(timed out)") {
		return "" // a mutant may wait for ever
	}
	panicked := r.code == 2 && strings.Contains(r.err, "panic: ")
	if sanitizerReport.MatchString(r.err) {
		// What is still alive when a program panics is not a leak.
		if panicked && !strings.Contains(r.err, "AddressSanitizer:") && !strings.Contains(r.err, "ThreadSanitizer:") {
			return ""
		}
		return "sanitizer report"
	}
	if r.code != 0 && !panicked && r.code != 1 {
		return fmt.Sprintf("exit status %d", r.code)
	}
	return ""
}

func clip(s string) string {
	if len(s) > 2500 {
		return s[:2500]
	}
	return s
}

// Try runs one generated program and its mutants in dir, which stays when
// something fails.
func Try(seed int64, funcs, mutants int, dir string, tsan bool, seeds int) (st Stats, fails []string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return st, []string{err.Error()}
	}
	bad := func(name, src, what string) {
		st.Failures++
		f := filepath.Join(dir, name+".alloy")
		os.WriteFile(f, []byte(src), 0o644)
		fails = append(fails, fmt.Sprintf("%s: %s", f, clip(what)))
	}
	p := Generate(seed, funcs)
	st.Programs = 1
	Check(p, dir, tsan, true, seeds, bad)
	r := rand.New(rand.NewSource(seed * 7919))
	for i := range mutants {
		src := Mutate(r, p.Src)
		accepted, what := CheckMutant(src, dir)
		switch {
		case what != "":
			bad(fmt.Sprintf("mutant%d", i), src, what)
		case accepted:
			st.Accepted++
		default:
			st.Rejected++
		}
	}
	if len(fails) == 0 {
		os.RemoveAll(dir)
	}
	return
}

// Check compares a valid program with its model.
func Check(p *Program, dir string, tsan, native bool, seeds int, bad func(name, src, what string)) {
	src := filepath.Join(dir, "main.alloy")
	os.WriteFile(src, []byte(p.Src), 0o644)
	type variant struct {
		name     string
		opt      int
		sanitize string
	}
	vs := []variant{{"asan", 0, "address"}, {"O3", 3, ""}}
	if tsan {
		vs = append(vs, variant{"tsan", 1, "thread"})
	}
	for _, noOpt := range []bool{true, false} {
		res, err := interpret(src, noOpt)
		if errors.Is(err, interp.ErrUnsupported) {
			continue
		}
		if err != nil {
			bad("main", p.Src, fmt.Sprintf("interpreter, no MIR optimiser %v: %v", noOpt, err))
			return
		}
		lines, drops := split(res.Stdout)
		if res.Exit != 0 || !slices.Equal(lines, p.Want) || !slices.Equal(drops, p.Drops) {
			bad("main", p.Src, fmt.Sprintf("interpreter, no MIR optimiser %v: exit %d or output differs", noOpt, res.Exit))
			return
		}
	}
	if !native {
		return
	}
	for _, v := range vs {
		bin := filepath.Join(dir, v.name)
		if _, err := build(src, bin, v.opt, v.sanitize); err != nil {
			bad("main", p.Src, "valid program not compiled: "+err.Error())
			return
		}
		// Once as users run it, then under chosen schedules.
		envs := [][]string{nil}
		for i := range seeds {
			envs = append(envs, []string{fmt.Sprintf("ALLOY_SCHED_SEED=%d", i+1)})
		}
		for _, env := range envs {
			name := strings.Join(append([]string{v.name}, env...), " ")
			r := execute(bin, env...)
			if f := memoryFault(r); f != "" || r.code != 0 {
				bad("main", p.Src, fmt.Sprintf("%s: %s, status %d\n%s", name, f, r.code, r.err))
				return
			}
			lines, drops := split(r.out)
			if !slices.Equal(lines, p.Want) {
				i := 0
				for i < len(lines) && i < len(p.Want) && lines[i] == p.Want[i] {
					i++
				}
				bad("main", p.Src, fmt.Sprintf("%s: output differs at line %d: got %q want %q", name, i, at(lines, i), at(p.Want, i)))
				return
			}
			if !slices.Equal(drops, p.Drops) {
				bad("main", p.Src, fmt.Sprintf("%s: dropped %v, want %v", name, drops, p.Drops))
				return
			}
		}
	}
}

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return "<end>"
}

// CheckMutant: what is accepted runs clean and does the same at -O0 and -O3.
func CheckMutant(code, dir string) (accepted bool, fault string) {
	src := filepath.Join(dir, "mutant.alloy")
	os.WriteFile(src, []byte(code), 0o644)
	bin, fast := filepath.Join(dir, "m"), filepath.Join(dir, "m3")
	rejected, err := build(src, bin, 0, "address")
	if rejected {
		return false, ""
	}
	if err != nil {
		return false, "not compiled: " + err.Error()
	}
	var violation *interp.Violation
	if _, err := interpret(src, false); errors.As(err, &violation) {
		return true, "accepted, but the interpreter found: " + violation.Msg
	}
	r := execute(bin)
	if f := memoryFault(r); f != "" {
		return true, fmt.Sprintf("accepted, then %s (status %d)\n%s", f, r.code, r.err)
	}
	if _, err := build(src, fast, 3, ""); err != nil {
		return true, "-O3: " + err.Error()
	}
	q := execute(fast)
	if strings.Contains(r.err, "(timed out)") {
		return true, ""
	}
	a, b := split(r.out)
	c, d := split(q.out)
	if r.code != q.code || !slices.Equal(a, c) || !slices.Equal(b, d) {
		return true, fmt.Sprintf("-O0 and -O3 differ: status %d and %d\n%s\n%s", r.code, q.code, r.err, q.err)
	}
	return true, ""
}
