# Rules between compiler parts

Read [SPEC.md](SPEC.md) first, then this, then the Go file of your input and
output: `ast/ast.go`, `types/types.go`, `hir/hir.go`, `mir/mir.go`,
`runtime/alloy_rt.h`. Those files are the interface. **Don't change them
without a strong reason.** If you must, make additive changes only, and list
each one in your final report.

- Go standard library only. The module is `github.com/anicoll/alloy`.
- All ast, hir and mir nodes are used as pointers (`*hir.Call`, `*mir.Assign`),
  except `mir.Place`, `mir.Proj`, `mir.Operand`, `ast.Param`-like list elements
  and other types stored by value in the definitions.
- Errors for the user: `diag.List` (package `diag`), one line each:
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
For a program with an `alloy.mod`, package `mod` and the driver also say what
each import means and what each package's symbols start with (`Imports`,
`Prefixes`); the checker doesn't look for packages itself then.
`Modules` and `Allow` say which module each dependency is of and what it may use;
`check/services.go` follows calls from there to the functions of std whose
comment has a `Uses:` line. A new std function that reaches the system needs that
line, and a new `extern func` a place in the table of `TestServices`.

`check/funcuses.go` follows the same calls for one function at a time, for
`alloyc doc -uses`. A function without a line there uses no services, so what it
can't tell is "more may be used". Generic functions have one limit, the last
rule below.

- Drops have no call in HIR. `check/funcneeds.go` lowers the program and reads
  them from MIR, where `lower` and `own` put them.
- A call or a drop through an interface value runs a method of a type boxed in
  what the function can call. A function that is given the value, in a
  parameter or a capture, can't tell what else it may be. So can't a generic
  function whose type parameter has an interface as its constraint, an
  interface parameter among them, when it calls a method of that argument or
  makes an interface value of it.
- A call of a func value is explained only when the value is a parameter or a
  capture, or a func literal called where it is written. A caller that passes a
  literal for the parameter doesn't inherit "more may be used". Func values in
  local variables are not followed.
- A chain is a shortest one in the graph. It doesn't say who calls a literal, and
  may go through a branch that can't run.
- A generator that the function is given runs its maker's body, when asked for
  a value and when dropped.
- One general rule about generic functions: a line speaks for the function's own
  code, with the type arguments that the package gives it. What a caller's own
  type brings to it (its `String`, `drop`, `clone`, `==`, hash) isn't counted,
  so a generic function without a line may still run them. What it does with an
  argument through an interface constraint is marked, as above.

`-uses -against` compares the services and the "more may be used", not the
chains.
std sources are embedded with `embed` from `std`.

## Data layout and calling convention (codegen, runtime, std)

| Type | LLVM |
|---|---|
| bool | `i1` in registers, `i8` in memory |
| String, List | `{ptr, i64 len, i64 cap}`. cap is in elements; 0 = storage not owned |
| Ref (shared) to String or List | `{ptr, i64 len}`; a function parameter of this type is passed as two arguments |
| other Ref, Box, RawPtr | `ptr` |
| Struct, Tuple | LLVM struct in declaration order |
| Array | `[N x T]` |
| Enum | `{tag, payload}`; tag is the smallest of i8/i16/i32; the payload is an aligned byte area big enough for every variant. Niche: an enum with one empty variant and one variant whose only payload is a Box, a Ref that is a single pointer, or a struct of just that (`error`), is one `ptr`, null = empty |
| Func | `{ptr code, ptr env, ptr envdrop}`; Ref to it is a pointer. Code takes the params, then `ptr env` |
| Void | void; no storage. Void-typed locals, fields and arguments vanish |

- Aggregates over 16 bytes are returned through a hidden first `sret` pointer
  and passed by pointer. A value that moves is the callee's to change; a copy
  type is read-only for the callee, which copies it if it assigns to it, so the
  caller can pass a place it knows nobody writes to (codegen: `frozen`).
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

## Names the checker expects in the prelude (`std/prelude/*.alloy`, package prelude)

Everything in the prelude is visible in every file without an import. Names
starting with `__` can be called only by the checker's desugaring and by std.

| Source | Becomes |
|---|---|
| `map[K]V`, `chan T`, `Task[T]`, `shared[T]`, `Mutex[T]`, `Atomic` | structs `Map[K, V]`, `Chan[T]`, `Task[T]`, `Shared[T]`, `Mutex[T]`, `Atomic` |
| `Option[T]`, `Result[T]`, `error` | `enum Option[T] { None; Some(T) }`, `enum Result[T] { Ok(T); Err(error) }` (`Result[void]` has an empty `Ok`), `struct error { body *__ErrorBody }`: the context and a `__Failure`, the interface value that type patterns look at (`__Plain` for an error that is only a text). `__error_of` makes an error of a value, `__take_failure` takes the value out |
| `make(chan T, n)`, `make(map[K]V)`, `shared(v)`, `mutex(v)`, `atomic(n)`, `errorf` | `__chan_new[T](n)`, `__map_new[K, V]()`, functions `shared`, `mutex`, `atomic` |
| `a + b`, `a == b`, `a < b` on strings | `__str_concat(a, b)`, `__str_eq(a, b)`, `__str_cmp(a, b) int` |
| `s += t` | `s.append(t)`: method on `mut string` |
| `string(bytes)`, `[]byte(s)`, `string(r)` | `__str_from_bytes(b []byte)`, `__bytes_from_str(s string)`, `__str_from_rune(r)` |
| `for i, r := range s` | `__rune_at(s, i) (rune, int)`: rune and its width in bytes |
| `m[k]`, `m[k] = v`, `m[k] += x` | `m.get(k)`, `m.insert(k, v)`, `m.__entry(k, zero) &mut V` |
| `for k, v := range m` | `i = m.__next(i)` (next used slot at or after `i`, or -1), `m.__key(i) &K`, `m.__value(i) &V` |
| `<-ch`, `ch <- v`, `close(ch)`, `ch` in range | `ch.recv() Option[T]`, `ch.send(v)`, `ch.close()`, repeated `recv` |
| `t.wait()`, `cancelled()`, `parallel(xs, f)` | ordinary prelude code |
| `xs.append(v)`, `append(xs, v)` | method; the function form is `{ t := move(xs); t.append(v); t }` |

A type that std implements over a `rawptr` (Map, Chan, Task, Shared, Mutex)
defines `drop`, and `clone` where cloning makes sense. For all other types the
checker generates `clone`, `==`, ordering of tuples and structs used with
`ordered`, `hash_of` and formatting from the parts.

### Formatting

`fmt.Printf("%5d %s\n", n, s)` becomes a block that makes a sink, calls one
method per piece and finishes:

```go
type __Fmt struct { buf []byte }
func __fmt_new() __Fmt
func (f mut __Fmt) raw(s string)                          // literal text, %s without width
func (f mut __Fmt) str(s string, width int, prec int, flags int)   // %s %q; prec -1 = none
func (f mut __Fmt) int(v int, base int, width int, prec int, flags int)
func (f mut __Fmt) uint(v uint, base int, width int, prec int, flags int)
func (f mut __Fmt) float(v float64, verb byte, bits int, width int, prec int, flags int)
func (f mut __Fmt) boolean(v bool, width int, flags int)
func (f mut __Fmt) rune(r rune, width int, flags int)
func [T any] (f mut __Fmt) hex(v []T, width int, prec int, flags int)   // %x %X %q of bytes
func __fmt_on(b mut []byte) &mut __Fmt   // Append: the list is the sink
func __fmt_stdout(f own __Fmt)      // Print, Println, Printf
func __fmt_stderr(f own __Fmt)
func __fmt_string(f own __Fmt) string
func __fmt_error(f own __Fmt) error
```

flags: 1 `-`, 2 `0`, 4 `+`, 8 `#`, 16 upper case (`%X`), 32 quote (`%q`), 64 space. Width 0 = none.
Lists, maps, structs, enums, tuples and Options get a generated function
`fmt$T(f mut __Fmt, v T, flags int)` that prints as Go's `%v` (`[1 2 3]`,
`map[a:1]`, `{Ann 30}`, `Some(3)`, `Circle(1.5)`, `None`). A type with a method
`String() string` uses it for `%v` and `%s`.

### std packages

`std/<name>/*.alloy`, package `<name>`. `fmt` has no functions of its own beyond the
compile-time ones and `fmt.Fprint*` later.
