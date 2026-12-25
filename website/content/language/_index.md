---
title: "Language"
description: "The Alloy language: tour, spec, concurrency, standard library and performance."
---

The Alloy language, from the Markdown in `lang/docs` in the repository.
The standard library reference is generated from comments in `lang/std`;
do not edit the pages under `lang/docs/std/` by hand — regenerate them
with `UPDATE=1 go test ./doc` from `lang/`.

- [Tour](tour/) — for Go programmers.
- [Spec](spec/) — the definition.
- [Stability](stability/) — what may change between versions, and how.
- [Concurrency](concurrency/) — tasks, scopes, cancellation and deadlock.
- [Standard library](std/) — every package `alloyc doc` knows.
- [Performance](performance/) — what the compiler promises not to hide.

Compiler internals (read after the spec):

- [Contracts](contracts/) — rules between compiler parts.
- [HIR notes](hir-notes/) — what `check` emits beyond `hir/hir.go`.
- [MIR notes](mir-notes/) — what `lower` emits beyond `mir/mir.go`.
