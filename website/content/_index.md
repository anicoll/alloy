---
title: "Alloy"
description: "A language with Go's look, no garbage collector and no data races, compiled ahead of time through LLVM."
---

Alloy is a language with Go's look, no garbage collector and no data races,
compiled ahead of time through LLVM. Files end in `.alloy`; the compiler is
`alloyc`. It is an early draft: expect compiler bugs, missing library
functions and changes to the language. Nothing is stable.

## Start here

- [Tour](language/tour/) — the language for Go programmers.
- [Spec](language/spec/) — the definition. When code and spec disagree, one
  of them is a bug.
- [Standard library](language/std/) — generated from the comments in
  `lang/std`, the same text `alloyc doc` prints.
- [Concurrency](language/concurrency/) and
  [Performance](language/performance/).

Compiler internals live in [Contracts](language/contracts/),
[HIR notes](language/hir-notes/) and [MIR notes](language/mir-notes/).

## Install

You need Go 1.27 or later and clang 18 or later. On Ubuntu 24.04:

```sh
sudo apt-get install clang-18 lld-18
export PATH=/usr/lib/llvm-18/bin:$PATH

git clone https://github.com/anicoll/alloy
cd alloy/lang
go install ./cmd/alloyc
export PATH="$(go env GOPATH)/bin:$PATH"
alloyc vscode                # VS Code extension; see editors/ for others
```

Then:

```sh
alloyc new hello
cd hello
alloyc run . --loud Ann     # HELLO, Ann!
alloyc test                 # run main_test.alloy
alloyc build                # writes ./hello
```

`alloyc help` lists every command. The full install notes are in
[lang/README.md](https://github.com/anicoll/alloy/blob/main/lang/README.md).

## Not the analyser

This site documents the Alloy language. The `golife` / `alloy` analyser in
the rest of the repository (inferred lifetimes for Go) is documented in
[`docs/` on GitHub](https://github.com/anicoll/alloy/tree/main/docs) and in
the [top-level README](https://github.com/anicoll/alloy).
