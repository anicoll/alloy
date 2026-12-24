// Command alloyc compiles Alloy programs.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/lang/driver"
)

const usage = `usage:
  alloyc build [flags] <file.alloy | dir>
  alloyc run   [flags] <file.alloy | dir> [args...]
  alloyc check <file.alloy | dir>

flags:
  -o out        output file
  -O0 .. -O3    optimisation level (default -O3)
  -cpu name     native (default), baseline, or a CPU name
  -g            keep debug symbols
  --emit=kind   ast, hir, mir, mir-opt, llvm or asm
  --sanitize    find memory errors and leaks at run time (slow);
                --sanitize=thread finds data races
  --time        print how long each phase takes
  --no-mir-opt  skip Alloy's own optimiser (for finding compiler bugs)
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "alloyc: "+format+"\n", a...)
		return 1
	}
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	cmd := args[0]
	if cmd != "build" && cmd != "run" && cmd != "check" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	o := driver.Options{Opt: 3, CPU: "native", Stdout: os.Stdout, Stderr: os.Stderr}
	var rest []string
	optSet := false
	for i := 1; i < len(args); i++ {
		a := args[i]
		// The flags of run end at the file: what follows belongs to the program.
		if cmd == "run" && o.Input != "" {
			rest = args[i:]
			break
		}
		value := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case a == "-o" || a == "--o":
			o.Out = value()
		case len(a) == 3 && strings.HasPrefix(a, "-O") && a[2] >= '0' && a[2] <= '3':
			o.Opt, optSet = int(a[2]-'0'), true
		case a == "-cpu" || a == "--cpu":
			o.CPU = value()
		case strings.HasPrefix(a, "-cpu=") || strings.HasPrefix(a, "--cpu="):
			o.CPU = a[strings.IndexByte(a, '=')+1:]
		case a == "-g":
			o.Debug = true
		case strings.HasPrefix(a, "--emit=") || strings.HasPrefix(a, "-emit="):
			o.Emit = a[strings.IndexByte(a, '=')+1:]
		case a == "--sanitize" || a == "--sanitize=address":
			o.Sanitize = "address"
		case a == "--sanitize=thread":
			o.Sanitize = "thread"
		case a == "--no-mir-opt":
			o.NoMIROpt = true
		case a == "--time" || a == "-time":
			o.Time = true
		case strings.HasPrefix(a, "-"):
			return fail("unknown flag %s", a)
		case o.Input != "":
			return fail("one input at a time: %s and %s", o.Input, a)
		default:
			o.Input = a
		}
	}
	if o.Input == "" {
		return fail("no input file")
	}
	if o.Sanitize != "" && !optSet {
		o.Opt = 0
	}
	switch o.Emit {
	case "", "ast", "hir", "mir", "mir-opt", "llvm", "asm":
	default:
		return fail("unknown --emit kind %q", o.Emit)
	}
	var err error
	code := 0
	switch cmd {
	case "build":
		err = driver.Build(o)
	case "check":
		err = driver.Check(o)
	case "run":
		code, err = driver.Run(o, rest)
	}
	if errors.Is(err, driver.ErrDiagnostics) {
		return 1
	}
	if err != nil {
		return fail("%v", err)
	}
	return code
}
