# Rules between compiler parts

Read [SPEC.md](SPEC.md) first, then this, then the Go file of your input and
output: `ast/ast.go`, `types/types.go`, `hir/hir.go`, `mir/mir.go`,
`runtime/alloy_rt.h`. Those files are the interface. **Don't change them
without a strong reason.** If you must, make additive changes only, and list
each one in your final report.

- Go standard library only. The module is `github.com/anicoll/alloy/lang`.
- All ast, hir and mir nodes are used as pointers (`*hir.Call`, `*mir.Assign`),
  except `mir.Place`, `mir.Proj`, `mir.Operand`, `ast.Param`-like list elements
  and other types stored by value in the definitions.
- Errors for the user: `diag.List` (package `lang/diag`), one line each:
  `file:line:col: error: message`, optionally followed by an indented
  `help: ...` line. Collect several, don't stop at the first. Never panic on
  bad input; panic only for a broken invariant between compiler parts.
- Same input, same output, byte for byte. Never iterate over a Go map to emit
  something.

## Entry points

```go
parser.ParseFile(path string, src []byte, d *diag.List) *ast.File
check.Check(pkgs *check.Input, d *diag.List) *hir.Program
lower.Lower(p *hir.Program) *mir.Program
own.Check(p *mir.Program, d *diag.List)      // moves, borrows; changes nothing
own.Elaborate(p *mir.Program)                // resolves Drop to nothing, a flag test, or a glue call
opt.Run(p *mir.Program, o opt.Options)
codegen.Emit(p *mir.Program, w io.Writer) error   // LLVM IR text
mir.Dump(p *mir.Program, w io.Writer)        // readable text, in mir/print.go
mir.Verify(p *mir.Program) error             // structural checks, in mir/verify.go
```

`check.Input` holds the parsed files of each package: prelude, std and user.
std sources are embedded with `embed` from `lang/std`.

## Data layout and calling convention (codegen, runtime, std)

| Type | LLVM |
|---|---|
| bool | `i1` in registers, `i8` in memory |
| String, List | `{ptr, i64 len, i64 cap}`. cap is in elements; 0 = storage not owned |
| Ref (shared) to String or List | `{ptr, i64 len}`; a function parameter of this type is passed as two arguments |
| other Ref, Box, RawPtr | `ptr` |
| Struct, Tuple | LLVM struct in declaration order |
| Array | `[N x T]` |
| Enum | `{tag, payload}`; tag is the smallest of i8/i16/i32; the payload is an aligned byte area big enough for every variant. Niche: an enum with one empty variant and one variant whose only payload is a Box, or a Ref that is a single pointer, is one `ptr`, null = empty |
| Func | `{ptr code, ptr env, ptr envdrop}`; Ref to it is a pointer. Code takes the params, then `ptr env` |
| Void | void; no storage. Void-typed locals, fields and arguments vanish |

- Aggregates over 16 bytes are returned through a hidden first `sret` pointer
  and passed by pointer to a caller-owned temporary (callee owns the contents).
  Smaller ones travel as LLVM values.
- Internal functions use `fastcc` and `internal` linkage. `extern func` uses the
  C convention: numbers and pointers only, a `&string`/`&[]T` parameter becomes
  `(ptr, i64)`, a `mut int` parameter a pointer.
- Attributes: shared Ref params `noalias readonly nocapture nonnull` (not
  `noalias readonly` if the pointee contains a Mutex, Atomic or other type with
  interior mutation: any struct holding a RawPtr, transitively); mut Ref params
  `noalias nonnull`; `dereferenceable(n)` on both; functions `nounwind willreturn`
  only where proven.
- Dropping a String or List frees `cap * size` when cap > 0, after dropping the
  elements of a List.

## MIR invariants (lower produces, own/opt keep, codegen relies on)

1. Every block ends in a terminator. Blocks[0] has no predecessors.
2. A local is assigned before it is read on every path, except where own proves
   otherwise and reports it.
3. `Move` empties the whole local. Moves out of projections happen only for the
   payload of an owned match temporary, a Box (`*b` moved out: lower then frees
   the shell with an explicit MemFree and a Forget), and tuple destructuring;
   there lower drops the parts nobody took and emits `Forget` for the local.
4. Every scope exit drops its initialised non-copy locals in reverse
   declaration order, then marks them StorageDead. `return` stores into local 0
   first, then runs defers, joins the task scope, then drops.
5. Index projections are unchecked; a BoundsCheck precedes them unless the
   checker marked the access Unchecked.
6. Calls don't unwind. `Never` calls are followed by Unreachable.
