# Stability

What may change between versions of `alloyc`, and how to find out. This file
decides the questions left open by the draft in `SPEC.md` and the README.

The language is draft 0 and the compiler is `0.1.0`. Nothing below is a
promise that draft 0 will become 1.0 unchanged; it is a promise about how
changes will be made and announced.

## Version numbers

The compiler version has the form `MAJOR.MINOR.PATCH`.

- **Before 1.0**, breaking changes may land in a minor bump (`0.2.0` after
  `0.1.0`), never silently: every breaking change is listed in
  [`../CHANGELOG.md`](../CHANGELOG.md) with how to update the code. A patch
  bump (`0.1.1`) contains only fixes that do not change what programs mean:
  a bug in a diagnostic, a crash on valid input, a wrong result.
- **From 1.0**, a minor bump is additive only, and breaking changes wait
  for the next major version. The language, the standard library, the
  command line and tool output then promise what the table below says.

`alloyc version` prints the compiler version and, for a build from a clone,
the commit it was built from.

## What is promised

| Area | Before 1.0 | From 1.0 |
|---|---|---|
| Language (`SPEC.md`) | Grammar, types, ownership and concurrency rules may change; programs that relied on draft behaviour must be updated. | Valid programs keep their meaning. Clarifications that only fix a contradiction in the spec do not count as breaking. |
| Standard library | Functions may be added, changed or removed. Removal follows the deprecation path below. | Exported names and signatures keep working. A function is deprecated for at least one minor release before it is removed. |
| Command line | Flags and commands may change. | Flags and commands accepted keep working; new ones are additive. Exit status keeps its meaning: `0` success, `1` the program was rejected, `2` a panic, other values a compiler or I/O failure. |
| Tool output | Diagnostics, `alloyc doc` text and HIR/MIR dumps may change in wording and layout. | Exit status and the meaning of a diagnostic are stable; wording is not. HIR/MIR dumps are never promised. |

## Never promised

- Generated code, and the internal layout of any package.
- Runtime internal functions: names starting with `rt_` are the C runtime's,
  and names starting with `__` are compiler or library internals.
- The text of an error that std returns. Ask for its type or its kind
  (SPEC §4.2 and §7).
- The exact text of a diagnostic, the order warnings are printed in, and
  the format of `alloyc doc` beyond the names and signatures it lists.
- Performance on a particular machine. `docs/PERFORMANCE.md` reports
  measurements, not guarantees.

## Removing something

Removal happens in steps, never at once:

1. **Warning.** A `// Deprecated: ...` comment on the declaration names the
   replacement. The compiler warns at every call site from another package
   (`warning: Sum is deprecated: ...`), and the warning appears in
   `alloyc doc` output. The function still works.
2. **Waiting.** The deprecation survives at least one minor release, so
   users see the warning before the removal.
3. **Error.** The declaration is removed. Call sites now get an error,
   and the changelog entry for that release says what to write instead.

Deprecation is marked in the source, next to the declaration, so it is
visible to readers of the standard library as well as to the compiler.

## What a function borrows

What the result of a function borrows is worked out from its body
([SPEC](SPEC.md) §5 rule 7) and isn't in its signature. A caller can stop
compiling when it changes, so for a public function it is part of what a
library promises. For a package that compiles, `alloyc doc` says it under the
signature, and a listing shows what a release changes:

```sh
alloyc doc -lends > lends.txt         # save it with a release
alloyc doc -lends -against lends.txt  # before the next: prints what differs
```

The second command exits with 1 if anything differs, so CI can run it. A
result that borrows more, or a parameter that keeps more, can break callers.
Less of either can't. The public methods of private types are listed too, as
another package may reach them through a type that embeds one.

What a generic function lends depends on its types, and only those that the
package uses it with, outside its tests, are looked at. A function with a
parameter of an interface type counts as one. `-lends` names on the error
output those that it could look at for some types or for none. A change in them
can break a caller without a difference in the listing.

The listing is for one package. It follows the rules for tool output above.

## Language version of a project

There is no project file yet (see #226), so a project cannot name the
language version it was written for. Until there is one, the compiler
version is the statement of the language version: a program written for
`0.1.0` is a draft-0 program.

When the project file lands it will carry a language version. The decision
taken here, so #226 can implement it without reopening the question:

- A newer `0.x` compiler accepts projects written for an older `0.x`
  language version. Draft 0 promises nothing, so acceptance is best
  effort: if a change breaks the project, the error names the change and
  the changelog says how to update.
- A `1.0` compiler refuses a `0.x` language version, with an error that
  names the version it needs. Draft code is not silently reinterpreted
  under the 1.0 contract.
- The project file records the version the project was written for, not
  the newest compiler available.

## Changelog

`../CHANGELOG.md` lists every release, breaking changes first, each with
the update to make. Read it before upgrading: in draft 0 there is no
automatic migration (`alloyc fix` does not exist yet).

## Frozen programs in CI

`compat/` holds a small set of programs written against the draft-0
surface. CI builds and runs them with the current compiler
(`TestCompat` in `tests/compat_test.go`) and fails if any of them stops
compiling, produces a warning, or changes output. They are the tripwire
for accidental breakage: a deliberate breaking change updates them and
the changelog in the same commit.
