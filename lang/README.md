# Alloy

A language with Go's look, no garbage collector and no data races, compiled
ahead of time through LLVM. Files end in `.alloy`; the compiler is `alloyc`.

## Status

An early draft. It can build real command-line programs, but it is new: expect
compiler bugs, missing library functions and changes to the language. Nothing is
stable. It has been developed and tested on Linux (amd64); macOS is untested.
It is separate from the `alloy` tool in the rest of this repository.

## Install

You need Go 1.27 or later and clang 18 or later. With `ld.lld` on the `PATH`
programs are also optimised at link time.

```sh
# Ubuntu 24.04
sudo apt-get install clang-18 lld-18
export PATH=/usr/lib/llvm-18/bin:$PATH

git clone https://github.com/anicoll/alloy
cd alloy/lang
go install ./cmd/alloyc     # puts alloyc in $(go env GOPATH)/bin
export PATH="$(go env GOPATH)/bin:$PATH"
```

`ALLOYC_CC` names another C compiler, such as `clang-18`.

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
| `alloyc run <file or dir> [args]` | builds and runs |
| `alloyc build [-o out] [file or dir]` | builds an executable |
| `alloyc check [file or dir]` | reports errors only |
| `alloyc test [-v] [-run name] [dir/...]` | runs `_test.alloy` tests |
| `alloyc fmt [-w] [-check] [paths]` | formats source, keeping comments |
| `alloyc version`, `alloyc help` | |

`-O0` and `-O1` build faster. An unchanged program isn't built twice.
`alloyc build --pgo=collect` helps to build one laid out for typical input
([PERFORMANCE.md](docs/PERFORMANCE.md)).

A directory is one package. A package of your own in a subdirectory is imported
as `import "./name"`.

`fmt` fixes indentation, common spacing and blank lines. It does not move line
breaks or align columns, so it changes less than `gofmt`.

## Learn

- [docs/TOUR.md](docs/TOUR.md): the language for Go programmers.
- [docs/SPEC.md](docs/SPEC.md): the definition.
- [examples](examples): command-line tools: a CSV query tool (`csvq`), a
  parallel log summary (`logan`), Markdown to HTML, a disk usage tree (`du`), a
  calculator with its own packages (`calc`), password generation and a key-value
  file.

```sh
alloyc run examples/csvq.alloy -sum salary -group dept examples/testdata/people.csv
alloyc run examples/logan examples/testdata/logan.a.log
```

## Limits

- No type switches on interface values, struct patterns, local types, type
  aliases, struct embedding or self-calling closures yet.
- The standard library is small: `args bufio errors fmt math os path rand
  sort strconv strings sync testing time unicode`.
- No networking, no running of other programs, no C library bindings beyond
  `extern func`.
- Build times are clang's: a second or so for a small program.

## Working on the compiler

```sh
cd lang
gofmt -l . && go vet ./... && go test ./...
runtime/test/run.sh
```
