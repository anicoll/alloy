# The Alloy language, draft 0

Go's look, no garbage collector, no data races, and the fastest machine code we
can produce. Files end in `.alloy`. The compiler is `alloyc`. Nothing here is
stable. **This file is the contract between compiler parts: when code and spec
disagree, one of them is a bug.**

Priority order when a choice has to be made: 1. memory safety, 2. speed of the
compiled program, 3. looking like Go, 4. everything else.

## 1. Pipeline

```
.alloy source
  -> ast    (syntax tree)                       package parser
  -> hir    (typed, monomorphic, desugared)     package check
  -> mir    (Alloy's own IR: a control-flow
             graph over typed places, with
             ownership explicit)                package lower
  -> mir    (moves + borrows checked, drops
             placed, optimised)                 packages own, opt
  -> LLVM IR text -> clang -O3 + LTO with the C runtime -> executable
                                                package codegen
```

MIR exists because LLVM can't see ownership. The MIR passes prove what a value
owns, delete drops and bounds checks that aren't needed, and pass the facts on
to LLVM as `noalias`, `readonly`, `nonnull`, `dereferenceable`, `range`.

`alloyc build|run --sanitize` compiles the program and the runtime with
AddressSanitizer: out-of-bounds access, use after free, double free and leaks
stop the program with a report. `--sanitize=thread` finds data races. Without an
`-O` flag they use `-O0`. The compiler is meant to make every report impossible,
so one is a compiler or library bug. `ALLOY_SANITIZE=1 go test ./tests` runs the
corpus this way.

## 2. Lexical structure

Go's rules, including automatic semicolon insertion, comments, number, rune,
string and raw string literals. `?` , `)`, `]`, `}` also end a statement at a
newline. A newline directly followed by `.name` continues the expression, so
method chains can start lines with `.`.

Keywords: `break case chan const continue default defer else enum extern for
func go if import interface map match mut own package range return scope select
struct switch type var`. `Some None Ok Err true false` are predeclared names.

## 3. Declarations

```go
package main

import "strings"                    // std package
import "./geometry"                 // directory next to this package

const limit = 100                   // typed or untyped constants, iota works

type User struct {
    Name string
    Age  int
}

type Shape enum {                   // enum with payloads
    Circle(float64)
    Rect(float64, float64)
    Empty
}

type Stack[T any] struct { items []T }

func area(s Shape) float64 { ... }
func (s mut Stack[T]) Push(v own T) { s.items.append(v) }   // T bound by receiver
func Max[T ordered](a T, b T) T { ... }
extern func getpid() int32          // C function, no body
```

- There are no mutable package variables. `const` only.
- A `const` can also be an array of numbers, bools or strings written out,
  `const primes = [5]int{2, 3, 5}`: it is read-only data in the executable.
- Names starting with a capital are exported from a package, as in Go.
- A program is `package main` with `func main()`, `func main() Result[void]`
  (an `Err` prints `error: msg` on stderr and exits 1).
- All `.alloy` files in a directory form one package. Files ending in
  `_test.alloy` are left out of builds.

## 4. Types

| Type | Notes |
|---|---|
| `bool int int8..int64 uint uint8..uint64 uintptr byte rune float32 float64` | `int` is 64-bit. Overflow wraps. |
| `string` | UTF-8, immutable contents, owned. Literals cost nothing. |
| `[]T` | owned growable list |
| `[N]T` | inline array |
| `map[K]V` | hash map, `K` must be `comparable` |
| `*T` | owned heap box of one `T`. Never nil. Fields auto-dereference. `&T{..}` and `box(v)` create one. |
| `struct`, `enum` | |
| `(A, B)` | tuple, mainly for several results: `a, b := f()` |
| `func(A, mut B, own C) R` | function value; closures allowed |
| `Option[T]` = `None \| Some(T)`, `Result[T]` = `Ok(T) \| Err(error)` | in the prelude |
| `error` | an owned message. `errorf("..", args)`, `e.message()` |
| `chan T`, `Task[T]`, `shared[T]`, `Mutex[T]`, `Atomic` | see §8 |
| `&T`, `&mut T` | **borrow**. Only allowed as a function result, possibly inside `Option`, `Result` or a tuple. Locals get it by inference. |

**Copy types** are numbers, bool, borrows, `rawptr`, and structs, arrays,
tuples and enums made only of copy types with no `drop` method. All other types
**move**.

There is no `nil`. `var x T` and a missing struct field need T to have a zero
value: numbers, bool, `""`, empty list, empty map, `None`, and
structs/arrays/tuples of those. Anything else is an error asking for a value.

Generics: `func F[T any, U comparable](..)`. Constraints: `any`, `comparable`,
`ordered`, `number`, or an interface. Type arguments are inferred from
arguments, or written `F[int](x)`. Every instantiation is compiled separately
(no boxing, no dictionaries) and **the body is type-checked per
instantiation**.

Interfaces: `type Writer interface { mut Write(p []byte) Result[int] }`. An
interface is both a constraint and a type of its own (§4.1). A method written
`mut M(..)` may change the value it is called on; `M(..)` only reads it.

A type with a method `func (x mut T) drop()` has it called automatically when a
value dies, before its fields are dropped. Such a type is never copy.

Variadic parameters: `func f(sep string, xs ...int)`, called `f(",", 1, 2)` or
`f(",", list...)`. `xs` is a `[]int`. The separate arguments are put into a new
list, so a value that moves is moved into it. Only declared functions and
methods can be variadic, not func literals or func types, and not `mut`.

### 4.1 Interface values

An interface type can be the type of a list element, field, map value, local,
result, channel element and `own` parameter:
`shapes := []Shape{Circle{1}, Square{2}}`.

- An interface value owns a concrete value on the heap: it is the pair
  `{data, vtable}`. A concrete value turns into one wherever the interface type
  is expected, which **moves** the value in (a copy type is copied). It moves,
  can't be compared, has no zero value, and dropping it drops the concrete value
  (running its `drop` method).
- `func f(x I)` (borrowed, `mut` or `own` parameter of a declared function) stays
  **generic**: called with a concrete type it is compiled for that type and
  dispatches statically. Called with an interface value it dispatches through
  the vtable.
- Parameters of func values, func literals and interface methods really have the
  interface type. A variable or a part of one is **lent** to them without
  allocating (`&I` is a pointer to a pair on the caller's stack); it stays
  borrowed like any other borrow. A temporary is moved to the heap. `go` and
  `defer` can't lend a variable: store it in a variable of type `I` first. A
  `mut` parameter of type `I` needs a variable of type `I`.
- A type can be used as `I` if it has all of I's methods. A method that changes
  its receiver (`mut`) needs `mut` in the interface; a method that takes its
  receiver (`own`) can't be called through an interface, so such a type can't be
  used. A value that holds a borrow can't become an interface value.
- An interface value can't be converted to another interface, and there is no
  type switch or downcast yet: use an enum where the set of types is closed.
- `clone` exists only if the interface declares it. `%v` uses the interface's
  `String() string`; without one the value can't be printed.
- An interface can't have methods declared on it.
- The vtable is a constant `{drop, size, align, type id, methods in interface
  order}`, so LLVM can call directly where it sees which value it is.

## 5. Ownership

1. Every value has one owner. When the owner goes out of scope, it is freed.
2. **Parameters borrow by default** (`x T`, read only). `x mut T` is an
   exclusive borrow that may write; the caller sees changes. `x own T` takes
   the value. The same three modes apply to receivers. For copy types all of
   `x T` and `x own T` just copy; the parameter itself is not assignable.
   (Rebind with `y := x`.)
3. Call sites need no markers: the parameter's mode decides. A `mut` argument
   must be a mutable place. Passing a place to an `own` parameter moves it.
4. `b := a` for a non-copy local `a` moves. Using `a` afterwards is an error.
   Assigning to `a` again makes it usable.
5. `b := a.field`, `b := a[i]`, `for _, b := range xs` **borrow** when the type
   is not copy. To own it, write `.clone()`. To take it out, use
   `replace(a.field, newValue)`, `opt.take()`, `xs.pop()`, `xs.remove(i)`.
6. A struct, enum, list, map or channel can't contain a borrow, except
   `Option`, `Result` and tuples used as results and locals. Storing a borrow
   is an error that suggests `.clone()`.
   A func value that is owned or stored (in a struct, list, map or `own`
   parameter) never borrows, whatever way it got there, so a function may keep
   what it takes with `own` anywhere. Inside a closure, a func value taken out
   of a captured variable or a `mut` parameter (`replace`, `swap`) counts as one
   that borrows, unless it was in a list, box or struct.
7. A function may return a borrow (`-> &T` in the signature, written
   `func first(xs []User) &User`). The result borrows from every borrowed
   parameter. Returning a borrow of a local is an error.
8. While a borrow is still going to be used, its source can't be moved,
   written or dropped, and can't be read either if the borrow is mutable.
   A borrow ends at its last use, not at the end of its block.
9. `xs[a:b]` and `s[a:b]` are borrowed windows. A window passed to a `mut []T`
   parameter is exclusive, whatever its bounds: two windows of one list can't be
   changed at the same time, even if they don't overlap. A window can't grow:
   `append`, `insert` or `reserve` on one through a `mut` parameter panics, and
   so do `replace(w, v)` and `swap(w, v)`, which would take the list away.
10. Every local is assignable. Taking `mut` of a local needs no marker.
11. `move(x)` moves a local explicitly. `move(x.f)` takes the field `f` out of
    an owned local struct without a `drop` method and gives up `x`: its other
    fields are dropped, and `x` can't be used again until assigned.
12. `clone()` exists on every type whose parts can be cloned; it is generated.
13. `drop` runs by itself. Calling `x.drop()` is an error; `move(x)` as a
    statement, or a narrower block, ends a value early.

## 6. Expressions and statements

Go's operators and precedence, with these differences:

- Conversions `T(x)` between numeric types. `string(bytes)`, `[]byte(s)`,
  `string(r)` for a rune copy into new storage. Mixed numeric arithmetic is an
  error; untyped constants adapt.
- `s1 + s2` allocates a new string. `s += t` appends in place. `==`, `<` compare
  contents. `==` works on any `comparable` type (structs, enums, tuples, arrays
  of comparables, strings).
- `s[i]` is a byte, `len(s)` bytes. `for i, r := range s` yields runes.
- `x?` on `Result[T]` yields the value or returns the error from the function.
  On `Option[T]` it returns `None`. The function must return `Result`/`Option`.
- `match`:
  ```go
  area := match s {
      Circle(r)  => 3.14 * r * r
      Rect(w, h) => { x := w * h; x }      // a block's last expression is its value
      _          => 0.0
  }
  ```
  Patterns: variants (nested), literals, `a | b`, names, `_`, tuples `(p, q)`,
  and guards `P if cond =>`. A guard can't change what is being matched. Must be
  exhaustive. Matching a place borrows from
  it; matching a temporary or `move(x)` gives owned bindings. Arms are
  separated by newlines or commas. A `match` arm of type "never returns"
  (`return`, `break`, `continue`, `panic`) fits any type.
- `if Some(v) := expr { } else { }` and `for Some(v) := expr { }` test one pattern.
- `if`, `for` (all Go forms, `range` over lists, arrays, strings, maps,
  channels and integers), labelled `break`/`continue`, `switch` (expression and
  condition forms, no fallthrough), `defer` (a call, run at function exit in
  reverse order), `++`, `--`, op-assignment, `a, b = b, a` on copy types,
  `swap(xs, i, j)` for lists.
- Enum variants are written `Shape.Circle(1.0)`; inside patterns, or when the
  expected type is known, `Circle(1.0)` is enough.
- `Point{X: 1, Y: 2}`, `Point{1, 2}`, `[]int{1, 2}`, `[3]int{1, 2, 3}`,
  `map[string]int{"a": 1}`, `[]T{}`.
- Closures `func(x int) int { return x * k }` capture by borrow (copy types
  that the closure doesn't assign are copied). `own func(...) {...}` moves its
  captures in and may be returned or stored; a borrowing closure may not.
  A closure that changes what it borrowed is itself exclusive: it can't be
  copied into two tasks, or passed to itself. An `own` closure that changes its
  captures (also through a name bound by a pattern) can be reached from several places, so it is checked at run time:
  calling it while it is already running, in this task or another, panics. It
  can't return a borrow.
- `len(x)`, `cap(x)`, `make([]T, n)` (zeroed), `make([]T, 0, cap)`,
  `make(chan T, cap)`, `make(map[K]V)`, `append(xs, a, b)` (takes and returns
  the list), `min`, `max`, `panic(msg)`, `print`-family via `fmt`.

In `a[i]` and `a[i:j]` the index operands are evaluated before `a` is looked at,
so `xs[f(xs)]` sees the list as `f` left it.
As in Go: `min`/`max` of floats give NaN if any argument is NaN and put -0
below +0; index expressions on the left of an assignment are evaluated before
the value; `defer` evaluates a call's arguments when it runs (arguments that own
storage are borrowed until the function returns); a trailing comma may follow
the last match arm.

Out-of-range index, slice bounds, integer division by zero, and unwrapping
`None`/`Err` panic. **A panic prints `panic: msg` and `file:line` to stderr and
exits with code 2.** It doesn't unwind or run defers.

Discarding a `Result` from a call in statement position is an error; write
`_ = f()`.

## 7. Standard surface in draft 0

Prelude methods (written in Alloy, `std/prelude/*.alloy`):

- list: `append(v)`, `extend(xs)` , `pop() Option[T]`, `remove(i) T`,
  `insert(i, v)`, `clear()`, `truncate(n)`, `reserve(n)`, `first()`/`last()`
  `Option[&T]`, `get(i) Option[&T]`, `contains(v)`, `index(v) Option[int]`,
  `reverse()`, `sort()`, `sort_by(less)`, `map(f)`, `filter(pred)` (clones
  kept items), `fold(init, f)`, `each(f)`, `any(f)`, `all(f)`, `join(sep)`
  for `[]string`; on `[]Result[T]`: `partition() ([]T, []error)`, `all_ok() Result[[]T]`.
- map: `m[k]` yields `Option[&V]`; `m[k] = v`; `m[k] += x` starts from zero;
  `get(k)`, `get_mut(k)`, `get_or(k, d)`, `has(k)`, `insert(k, v)`,
  `remove(k) Option[V]`, `keys()`, `values()`, `clear()`, `len(m)`.
  Iteration order is insertion order if nothing was removed.
- Option: `is_some is_none unwrap expect(msg) or(v) or_else(f) map(f) and_then(f)
  take ok_or(msg)`. Result: `is_ok is_err unwrap or(v) map(f) map_err(f)
  and_then(f) recover(f) context(msg) ok()`. `getOrElse` is an alias of `or`.
- Packages: `fmt strings strconv os bufio math time sort errors sync args path
  rand unicode testing json log regexp os/exec os/signal
  crypto/sha256 crypto/sha1 crypto/md5 hash/crc32 encoding/hex
  encoding/base64 encoding/csv bytes slices maps container/heap
  container/deque container/set container/list text/tabwriter`.
- `regexp` is RE2 syntax without `\p`; bytes that aren't valid UTF-8 are not
  matched by `.` or by classes.
- `exec.Run` and `Cmd.Run` collect output; a non-zero exit is `Ok` with
  `Code` set (`Check()` makes it an error). `Cmd.Attach` shares the standard
  streams, `Start` gives pipes. Cancelling the scope kills the child of a
  blocked `Run`, `Attach` or `Wait`.
- `time.Time` is a copy value: an instant since year 1, a monotonic reading and
  a location (`time.UTC`, `time.Local`, `time.FixedZone`). The zero value is
  year 1, UTC. `Format` and `Parse` take Go's layouts. A zone abbreviation that
  the local zone doesn't use parses as UTC.
- `log.Debug/Info/Warn/Error(msg, k, v, ..)` and `log.Print*/Fatal*/Panic*` are
  expanded like the `fmt` functions; lines go to stderr in one write. Arguments
  of a disabled level are not evaluated. `log.SetLevel` sets the level.
- `json.Encode`, `EncodeIndent` and `Decode[T]` are generated per type. A
  struct is an object of its exported fields (`json:"name,omitempty"`, `"-"`);
  keys match exactly, else ignoring ASCII case; unknown keys are skipped;
  missing ones leave the zero value, and are an error for a field without one.
  Maps are written in key order. `<`, `>`, `&`, U+2028 and U+2029 are escaped as
  in Go. A NaN or infinite float panics. `null` leaves a zero value. A
  struct field may be followed by a tag string; only `json` reads it.
- Spellings kept from Go: `os.Args`, `os.Stdin`, `os.Stdout`, `os.Stderr` used
  as values call the function of that name. `m[k].append(v)` and
  `m[k] = append(m[k], v)` on a map of lists start from an empty list. The
  `Result` of `fmt.Fprint*` may be discarded. `os.Exit` never returns, like
  `panic`. `fmt.Fprintf(&b, ..)` writes to the builder `b`.
- `bufio.NewScanner`, `NewReader` and `NewWriter` borrow the file and keep a
  handle of their own (`File.Share`), so `defer f.Close()` still works.
- Tests: `func TestX(t mut testing.T)` in `_test.alloy` files, run by
  `alloyc test`, each in its own process with the package directory as the
  working directory. `t.Errorf`, `t.Fatalf` and `t.Logf` are expanded like the
  `fmt` functions.

`fmt.Println`, `Print`, `Printf`, `Sprintf`, `Eprintln`, `Eprintf` and `errorf` are
expanded at compile time from the static argument types. The format string
must be a constant. Verbs: `%v %d %s %q %x %X %o %b %c %t %f %e %g %p %%` with width,
precision, `-`, `0`, `+`. Structs, lists, maps, enums, Options print
automatically with `%v`, in Go's style. Stdout is buffered and is flushed at
exit, on panic, and before reading stdin when it is a terminal.

## 8. Concurrency

- `t := go f(a, b)` starts a task and yields `Task[T]`. `t.wait()` gives the
  result (once; a second `wait` panics). `go func() { ... }()` works.
- Tasks are **stackful coroutines** run by a work-stealing scheduler on all
  CPUs. A blocked task costs its stack pages, not a thread.
- **Every function that contains `go` is a scope**: it doesn't return until its
  tasks are finished. `scope { ... }` makes a narrower one. If the function
  returns because of `?`, the scope is cancelled first, then joined.
- Tasks may borrow from their surroundings: the loan lasts until the scope
  ends. So the borrowed value must be declared outside that scope, and the
  borrow rules (many readers or one writer) make data races impossible.
- Bare `go f()` is an error if `f` returns `Result`/`Option`. Use the task or write
  `_ = go f()`. A failed task cancels nothing by itself.
- Cancellation is cooperative: blocking operations in a cancelled scope return
  early, and `cancelled()` can be polled.
- `ch := make(chan T, n)`; `ch <- v` moves `v` in; `<-ch` yields `Option[T]`,
  `None` once closed and empty; `for v := range ch`; `close(ch)`; Go's
  `select` with `case v := <-ch:` (v is `Option[T]`), `case ch <- v:`, `default:`.
  `ch.clone()` makes another handle to the same channel.
- `shared(v)` makes `shared[T]`, an atomically counted read-only handle;
  `.clone()` adds a handle. `Mutex[T]`: `mutex(v)`, `m.with(func(v mut T) { .. })`.
  `Atomic`: `atomic(0)`, `add(n)`, `load()`, `store(n)`, `cas(old, new)`. These
  two may be changed through a read-only borrow.
- `parallel(items, f)` splits work into chunks over all CPUs and returns
  `[]U` in order.
- `gen(own func(yield func(own T) bool) { .. })` is a `Gen[T]`, a coroutine that
  `for v := range g` or `g.next()` runs one value at a time. No `yield` while a
  task scope is open in its body.
- `time.After`, `time.WithTimeout`, `sync.TryParallel`, `sync.Semaphore` and
  `sync.RWMutex`, the seeded scheduler and the cost model are described in
  [CONCURRENCY.md](CONCURRENCY.md).
- If every task is blocked, the program panics with `all tasks are asleep - deadlock!`.

## 9. Low-level layer (std only)

Usable only in files under `std/`. This keeps the compiler small and lets LLVM
optimise the library like user code.

- `rawptr[T]`: copy, unchecked. `ptr_load(p) T` (moves out), `ptr_store(p, v)`
  (doesn't drop the old value), `ptr_add(p, n)`, `ptr_ref(p) &T`,
  `ptr_mut(p) &mut T`, `ptr_cast[U](p)`, `ptr_of(place) rawptr[T]`,
  `ptr_null[T]()`, `ptr_is_null(p)`.
- `size_of[T]()`, `align_of[T]()`, `needs_drop[T]()`, `drop_at(p)`,
  `drop_fn[T]() rawptr[byte]`, `forget(v)`, `hash_of(v) uint64`, `type_is[T, U]() bool`.
- `mem_alloc[T](n) rawptr[T]`, `mem_free(p, n)` (n = the count allocated),
  `mem_realloc(p, old, new)`, `mem_copy(dst, src, n)`, `mem_move`, `mem_zero(p, n)`.
- `list_ptr(xs)`, `list_cap(xs)`, `list_from_raw(p, len, cap) []T`,
  `list_set(xs, p, len, cap)`, `window_from_raw(p, len) &[]T`;
  `str_ptr(s)`, `str_from_raw(p, len, cap) string`, `str_window(p, len) &string`.
- `unchecked_get(xs, i) &T`, `likely(b)`, `unlikely(b)`.
- `extern func rt_...` calls the C runtime. A program can't declare an `rt_`
  name. It can declare other C functions; the compiler trusts their signatures,
  so this is the one place where a program can break memory safety.
- `func [T any] (s mut []T) append(v own T)`: type parameters before the
  receiver let the prelude add methods to built-in types.
