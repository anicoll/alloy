// Command alloyc compiles Alloy programs.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/target"
)

const usage = `alloyc compiles Alloy programs.

usage:
  alloyc new NAME                                 start a program in ./NAME
  alloyc get PATH[@VERSION]                       require a module of another repository
  alloyc mod init PATH | download | tidy | verify  manage alloy.mod and alloy.sum
  alloyc run   [flags] <file.alloy | dir> [args...]
  alloyc build [flags] [file.alloy | dir]
  alloyc check [file.alloy | dir]                 report errors only, unused functions included
  alloyc test  [flags] [dir | dir/...]            run the tests in _test.alloy files
  alloyc fmt   [-w] [-check] [paths...]           format source
  alloyc lsp                                      language server for editors
  alloyc doc [package[.symbol] | dir [symbol]]     documentation from comments
  alloyc doc -lends [-against file] [dir | path]  what public functions borrow and keep
  alloyc vscode                                   install the VS Code extension
  alloyc version
  alloyc help

flags of test (and -O0 .. -O3):
  -v             print every test and what it logs
  -run name      only tests whose name contains this
  -bench name    also time the benchmarks whose name contains this (. for all)
  -benchtime d   how long to time each benchmark (default 1s)
  -parallel n    how many tests may run at once
  -timeout d     time limit of one test (default 1m)
  -inputs n      inputs to try for each property check (default 100)
  -replay token  replay a failing property check from its token
  -seed n        scheduler seed for property checks (default 0)

flags of run, build and check:
  -o out        output file
  -O0 .. -O3    optimisation level (default -O3)
  -cpu name     native (default), baseline, or a CPU name
  -target os[/arch]  build or check for one system: linux or darwin,
                amd64 or arm64, or both as linux/arm64; a missing part
                is this machine's. A build's must match its clang
                (ALLOYC_CC for another system); test takes it too, and lsp.
  -g            keep debug information for gdb or lldb
  --emit=kind   ast, hir, mir, mir-opt, llvm or asm
  --sanitize    find memory errors and leaks at run time (slow);
                --sanitize=thread finds data races
  --pgo=collect build a program that records what it does in OUT.profile;
                --pgo=OUT.profile then builds one that is laid out for it
  --time        print how long each phase takes
  --no-mir-opt  skip Alloy's own optimiser (for finding compiler bugs)

An unchanged program isn't built twice; ALLOYC_CACHE=off turns that off.

Only get, mod download and mod tidy use the network. Modules are kept in
$ALLOY_MODCACHE, or in alloy/mod in the user's cache directory.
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
	switch cmd {
	case "build", "run", "check":
	case "fmt":
		return fmtCmd(args[1:])
	case "test":
		return testCmd(args[1:], os.Stdout, os.Stderr)
	case "doc":
		return docCommand(args[1:])
	case "lsp":
		return lspCmd(args[1:])
	case "vscode":
		return vscodeCmd(args[1:])
	case "new":
		return newCmd(args[1:])
	case "get":
		return getCmd(args[1:])
	case "mod":
		return modCmd(args[1:])
	case "version", "--version", "-version":
		fmt.Println(versionLine())
		return 0
	case "help", "-h", "--help", "-help":
		fmt.Print(usage)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "alloyc: unknown command %q\n\n%s", cmd, usage)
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
		case a == "-h" || a == "--help":
			fmt.Print(usage)
			return 0
		case a == "-o" || a == "--o":
			o.Out = value()
		case len(a) == 3 && strings.HasPrefix(a, "-O") && a[2] >= '0' && a[2] <= '3':
			o.Opt, optSet = int(a[2]-'0'), true
		case a == "-cpu" || a == "--cpu":
			o.CPU = value()
		case strings.HasPrefix(a, "-cpu=") || strings.HasPrefix(a, "--cpu="):
			o.CPU = a[strings.IndexByte(a, '=')+1:]
		case a == "-target" || a == "--target":
			if i+1 >= len(args) {
				return fail("%s: -target needs a target such as darwin or linux/arm64", cmd)
			}
			v := value()
			if v == "" {
				return fail("%s: -target needs a target such as darwin or linux/arm64", cmd)
			}
			if _, err := target.Parse(v, target.Host()); err != nil {
				return fail("%v", err)
			}
			o.Target = v
		case strings.HasPrefix(a, "-target=") || strings.HasPrefix(a, "--target="):
			v := a[strings.IndexByte(a, '=')+1:]
			if v == "" {
				return fail("%s: -target needs a target such as darwin or linux/arm64", cmd)
			}
			if _, err := target.Parse(v, target.Host()); err != nil {
				return fail("%v", err)
			}
			o.Target = v
		case a == "-g":
			o.Debug = true
		case strings.HasPrefix(a, "--emit=") || strings.HasPrefix(a, "-emit="):
			o.Emit = a[strings.IndexByte(a, '=')+1:]
		case a == "--sanitize" || a == "--sanitize=address":
			o.Sanitize = "address"
		case a == "--sanitize=thread":
			o.Sanitize = "thread"
		case strings.HasPrefix(a, "--pgo=") || strings.HasPrefix(a, "-pgo="):
			if o.PGO = a[strings.IndexByte(a, '=')+1:]; o.PGO == "" || cmd != "build" {
				return fail("usage: alloyc build --pgo=collect, then alloyc build --pgo=DIR")
			}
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
	if o.Input == "" && cmd != "run" {
		o.Input = "."
	}
	if o.Input == "" {
		return fail("no input file: alloyc run <file.alloy | dir> [args...]")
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
