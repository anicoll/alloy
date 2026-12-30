# Alloy

A language with Go's look, no garbage collector and no data races, compiled
ahead of time through LLVM. Files end in `.alloy`; the compiler is `alloyc`.

## Status

An early draft. It can build real command-line programs, but it is new: expect
compiler bugs, missing library functions and changes to the language. What may
change, how a change is announced, and how to update code is in
[docs/STABILITY.md](docs/STABILITY.md); releases are listed in
[CHANGELOG.md](CHANGELOG.md).

| System | State |
| --- | --- |
| Linux amd64 | Developed and measured here; everything is tested. |
| Linux arm64 | The programs, library and runtime tests run in CI. |
| macOS arm64 | As Linux arm64, with Apple's clang. |
| macOS amd64 | Written, but nothing has run it. |

On macOS a panic prints its message and line but no stack trace, and the
scheduler sleeps and wakes through pthreads, which is slower than Linux's futex.
`--sanitize=thread` is tested there; `--sanitize=address` and `--pgo` are not.

## Install

Download a prebuilt `alloyc` from the
[releases page](https://github.com/anicoll/alloy/releases) (Linux amd64 for
now). Verify it against `checksums.txt`, then put `alloyc` on your `PATH`:

```sh
tar -xzf alloyc-<version>-linux-amd64.tar.gz
sudo install -m 0755 alloyc /usr/local/bin/
```

Every way of installing `alloyc` still needs clang 18 or later to compile
programs; on Ubuntu:

```sh
sudo apt-get install clang-18 lld-18
export PATH=/usr/lib/llvm-18/bin:$PATH
```

With `ld.lld` on the `PATH` programs are also optimised at link time. On macOS the
clang of Xcode 16.3 or later is new enough (`xcode-select --install`).

Or build it with Go 1.27 or later:

```sh
go install github.com/anicoll/alloy/cmd/alloyc@latest
export PATH="$(go env GOPATH)/bin:$PATH"
```

Or from a clone, to work on the compiler:

```sh
git clone https://github.com/anicoll/alloy
cd alloy
go install ./cmd/alloyc
```

`alloyc version` names the release, or the exact commit, however it was
installed. `ALLOYC_CC` names another C compiler, such as `clang-18`. It may be a
script that runs clang with a `--target` and a sysroot: `alloyc` then builds for
that system.

## Quick start

```sh
alloyc new hello
cd hello
alloyc run . --loud Ann     # HELLO, Ann!
alloyc test                 # run main_test.alloy
alloyc build                # writes ./hello
```

`main.alloy` looks like this:

```go
package main

import (
	"args"
	"fmt"
)

func greeting(name string, loud bool) string {
	if loud {
		return "HELLO, " + name + "!"
	}
	return "Hello, " + name + "!"
}

func main() {
	p := args.New("hello", "Say hello.")
	p.Usage("[name]")
	p.Bool("loud", false, "shout")
	cl := p.MustParse()

	name := "world"
	rest := cl.Args()
	if len(rest) > 0 {
		name = rest[0].clone()
	}
	fmt.Println(greeting(name, cl.BoolValue("loud")))
}
```

```text
Hello, world!
```

## Commands

| Command | Does |
|---|---|
| `alloyc new NAME` | creates a program with a test |
| `alloyc get PATH[@VERSION]` | requires a module of another repository |
| `alloyc mod init PATH`, `download`, `tidy`, `verify` | manage `alloy.mod` and `alloy.sum` |
| `alloyc run <file or dir> [args]` | builds and runs |
| `alloyc build [-o out] [file or dir]` | builds an executable |
| `alloyc check [file or dir]` | reports errors only, in a program or a library, also in functions that nothing calls |
| `alloyc test [-v] [-run name] [-group] [-orders n] [-sanitize] [-bench name] [dir or dir/...]` | runs `_test.alloy` tests and benchmarks (`func BenchX(b mut testing.B)`) |
| `alloyc fmt [-w] [-check] [paths]` | formats source in the one standard style, keeping comments and line breaks |
| `alloyc lsp` | language server; editor setup in [editors/](editors/README.md) |
| `alloyc doc [pkg[.Symbol] or dir [Symbol]]` | documentation from comments; the whole standard library is in [docs/std/](docs/std/) |
| `alloyc doc -lends [-against file] [dir or path]` | lists what each public function's result borrows and what it keeps, or how that differs from an earlier listing |
| `alloyc version`, `alloyc help` | |

`-O0` and `-O1` build faster. An unchanged program isn't built twice.
`alloyc build --pgo=collect` helps to build one laid out for typical input
([PERFORMANCE.md](docs/PERFORMANCE.md)).

A directory is one package. A package of your own in a subdirectory is imported
as `import "./name"`.

## Packages from other repositories

A project can use packages from git repositories, each at a fixed version. There
is no central registry.

To publish a library, put an `alloy.mod` at the top of its repository and push a
version tag:

```sh
alloyc mod init github.com/bob/tables   # writes alloy.mod
git add alloy.mod tables.alloy
git commit -m "First release"
git tag v1.0.0
git push origin main v1.0.0
```

To use it:

```sh
alloyc mod init github.com/ann/report   # once, in your project
alloyc get github.com/bob/tables        # its latest release
```

Then `import "github.com/bob/tables"`. Commit `alloy.mod` and `alloy.sum`. On
another machine, `alloyc mod download` fetches them. Building never uses the
network. A dependency can use files, the network and so on only if a line in
`alloy.mod` allows it, such as `allow github.com/bob/tables files`; `get` shows
what it needs. [docs/PACKAGES.md](docs/PACKAGES.md) has the rules.

`fmt` fixes indentation, spacing, alignment and blank lines. It does not move
line breaks.

## When a program panics, and debugging

A panic prints the message and a stack trace with function names, files and
lines, also at `-O3`; inlined functions are listed. The running program pays
nothing for it: the table is at the end of the executable and only read when
it panics. `ALLOY_BACKTRACE=0` turns the trace off.

There is no `recover`. The one exception to a panic ending the program is an
HTTP server that sets `ContainPanics`, which loses only the request:
[Panics in handlers](docs/CONCURRENCY.md#panics-in-handlers) says what that costs.

`alloyc build -g` keeps DWARF line tables, variables and types for `gdb` or
`lldb` (`-O0 -g` to see every variable):

```sh
alloyc build -O0 -g -o app app.alloy
gdb -x editors/gdb/alloy.py ./app    # strings and lists print as values
(gdb) break app.alloy:12
```

## Learn

- [Online docs](https://anicoll.github.io/alloy/): the tour, spec and
  standard library reference, built from `docs/` by Hugo.
- [docs/TOUR.md](docs/TOUR.md): the language for Go programmers.
- [docs/SPEC.md](docs/SPEC.md): the definition.
- [examples](examples): command-line tools: a CSV query tool (`csvq`), a
  parallel log summary (`logan`), Markdown to HTML, a disk usage tree (`du`), a
  calculator with its own packages (`calc`), password generation, a key-value
  file, a to-do list, `grep`, `wc` and word counts, a JSON printer, a pipeline
  of tasks, and an HTTP client (`fetch`) and key-value server (`restkv`).
  Larger ones with packages and tests: a parallel searcher that knows ignore
  files (`sift`), a script interpreter (`tack`), a site builder (`press`) and a
  key-value store with a log, crash recovery and a server (`vault`).

```sh
alloyc run examples/csvq.alloy -sum salary -group dept examples/testdata/people.csv
alloyc run examples/logan examples/testdata/logan.a.log
```

## Limits

- The standard library is a subset of Go's; [docs/std/](docs/std/) lists
  all of it.
- TLS (`crypto/tls`, https) needs OpenSSL 3 on the machine that runs the
  program, loaded at its first use. No session resumption, and a server can't ask
  clients for certificates.
- HTTP/2 only over TLS, in the client only when asked for, without server push or
  priorities. No callbacks from C.
- Build times are clang's: a second or so for a small program.

## Working on the compiler

```sh
gofmt -l . && go vet ./... && go test ./...
runtime/test/run.sh
```

## Licence

[Apache License 2.0 with the LLVM exception](LICENSE). The runtime and standard
library become part of every program you build; the exception means you can ship
that program without including Alloy's licence or notices. One function in the
runtime comes from another project, under a licence that allows the same: see
[THIRD_PARTY.md](THIRD_PARTY.md).
