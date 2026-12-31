# The Alloy language, draft 0

Go's look, no garbage collector, no data races, and the fastest machine code we
can produce. Files end in `.alloy`. The compiler is `alloyc`. Nothing here is
stable yet; what may change and how removals are announced is in
[STABILITY.md](STABILITY.md). **This file is the contract between compiler
parts: when code and spec disagree, one of them is a bug.**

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
stop the program with a report (on macOS, leaks aren't looked for).
`--sanitize=thread` finds data races. Without an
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
import "github.com/bob/tables"      // package of another repository: see PACKAGES.md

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
- A `const` can also be an array, list, struct or tuple written out, of numbers,
  bools, strings, enum variants without data, and more of these:
  `const primes = []int{2, 3, 5}`, `const keys = [...]Key{{"enter", 13}, ..}`.
  It is read-only data in the executable, and nothing runs to build it. Types
  with a `drop` method, maps, boxes and calls are not allowed in it.
- `type A = B` gives a type a second name. `type A B` makes a new type when `B`
  is a number, bool, string, list, array or func type; for any other `B` it is
  an alias too. An alias can't have type parameters.
- A function body can declare types too, visible from there to the end of the
  block. They can use the function's type parameters, and can't have methods.
- In a `const` group a line without a value repeats the previous line's values.
- Names starting with a capital are exported from a package, as in Go.
- A program is `package main` with `func main()`, `func main() Result[void]`
  (an `Err` prints `error: msg` on stderr and exits 1).
- An import path whose first part has a dot is a package of a module, found
  through `alloy.mod` ([PACKAGES.md](PACKAGES.md)); std paths never have one.
  A path starting with `.` is relative.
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
| `*T` | owned heap box of one `T`. Never nil. Fields auto-dereference. `&T{..}` and `box(v)` create one. The compiler may keep one that can't outlive its function in the frame. |
| `struct`, `enum` | |
| `(A, B)` | tuple, mainly for several results: `a, b := f()` |
| `func(A, mut B, own C) R` | function value; closures allowed |
| `Option[T]` = `None \| Some(T)`, `Result[T]` = `Ok(T) \| Err(error)` | in the prelude |
| `error` | an owned text, or a value of any type with `Error() string`. See §4.2 |
| `chan T`, `Task[T]`, `shared[T]`, `Mutex[T]`, `Atomic` | see §8 |
| `&T`, `&mut T` | **borrow**. Allowed as a function result and, without `mut`, in a field or enum payload (§5 rule 6), also inside `Option`, `Result` or a tuple. Locals get it by inference. |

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

**Embedding.** A struct field written as a type only (`Base`, `*Base`, `pkg.T`,
`Pair[int]`, an interface) is embedded. Its name is the type's name, and its
fields and methods are promoted by Go's rules: a name of the struct itself wins,
then the least deep one, and two at the same depth are ambiguous (an error where
the name is used). It is resolved at compile time: `x.Name` is `x.Base.Name`, a
promoted method gets the embedded field as its receiver, and borrow checking
sees exactly that field. Promoted methods count for interfaces and `%v`. `drop`
and `clone` are never promoted. An interface embeds others by listing them; a
method may come from several if its type is the same. An interface that embeds
`comparable`, `ordered` or `number` can only be a constraint.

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
- **Type patterns** look at the type inside. `c Circle` matches a value of that
  type and binds it, `Circle` (or `Circle | Square`) only tests, and `w Writer`
  matches a value whose type implements the interface `Writer`. They are the arms
  of a `match`, or stand alone in `if c Circle := s { .. } else { .. }`. The
  modes are those of enum patterns: a match on a variable borrows (mutably if
  the arm changes the binding), a match on a temporary or `move(s)` takes the
  value out. A `match` needs an arm for everything else, as the set of types is
  open. The subject can't be replaced while an arm or guard refers to it. A type
  that the interface can never hold is an error. Type patterns can't be nested
  in other patterns. There are no type assertions.
- In a function compiled for a concrete type (`func f(x I)`, `func f[T I](x T)`)
  the arm is chosen at compile time, at no cost.
- A **shape pattern** asks which form that type has: `s struct`, `xs []_`,
  `m map[_]_`, or a generic type with `_` for each argument, as `o Option[_]`.
  Those are the only places `_` stands for a type, and `Shared[_]` is an
  error: a match looks through a shared value to what it holds. It takes a
  type parameter's value or `f.value` (§4.3), nothing else. The binding has
  the subject's type, so an arm that doesn't fit is **not checked**:
  `s struct => { for f := range fields(s) { .. } }` can stand beside
  `n int => ..` in one function. A name used only in such an arm still counts
  as used. `struct` fits a struct that a `fields` loop there goes over: one
  with a field visible to the package, or with none at all. A `map`, or
  another package's opaque type, isn't one. A shape pattern is an arm of its
  own, not an alternative of `|`.
- A match on such a type with no arm for it is an error at the call, outside
  generic code, that chose the type. When a `fields` loop led there, the error
  names the field.
- An interface value is used as another interface `J` like a concrete value is,
  if `I` has all methods of `J`: moved without allocating, or lent. Otherwise
  ask with `if j J := x`. A `j` made this way is a view: its `mut` methods can
  be called, but it can't be replaced as a whole.
- A function can't return a borrow of a value it lent as an interface itself:
  the pair lives in its frame.
- `clone` exists only if the interface declares it. An interface `I` with
  `clone() I` is implemented by every type that can be cloned and has the other
  methods; the copy becomes an `I` too. A `clone` of the type's own must return
  that type or an interface value that can be an `I`. `%v` uses the interface's
  `String() string`; without one the value can't be printed.
- An interface can't have methods declared on it.
- The vtable is a constant `{drop, size, align, type id, methods in interface
  order}`, so LLVM can call directly where it sees which value it is.

### 4.2 Errors

An `error` holds a text, or a value of any type that has a method
`Error() string`, and the context added to it on the way:

```go
type BadLine struct {
    File string
    Line int
}

func (b BadLine) Error() string { return fmt.Sprintf("%s:%d: not a setting", b.File, b.Line) }

func read(file string) Result[int] {
    text := os.ReadTextFile(file).context("read")?
    if !strings.Contains(text, "=") { return Err(BadLine{File: file.clone(), Line: 1}) }
    return Ok(len(text))
}

if b BadLine := e { fmt.Println("fix line", b.Line) }
```

- A value becomes an `error` wherever one is expected, such as in `Err(..)`,
  which **moves** it in. Its type must have `Error() string`, which only reads
  the value, and it must be possible to clone it. A value that holds a borrow, or
  one in a box (`&BadLine{..}`), can't become an error. A variable isn't lent to a
  parameter `e error`: store it as an `error` first, or pass a copy. An interface
  value can become an `error` if its interface asks for `Error() string` and for
  its own `clone`.
- `errorf("..", args)` and `errors.New` make an error that is only a text.
- **Type patterns** (§4.1) on an `error` look at the value inside, whatever
  context was added. An error that is only a text matches none of them. A `match`
  needs an arm for everything else. Taking the value out of an error drops the
  context.
- `e.context("start")` puts text in front, with a colon and a space, and changes
  nothing else. So do `context` on a `Result`, `errors.Wrap(e, "start")` and
  `errorf("start: %w", e)`; the last two copy `e`.
  `%w` must be the last thing in the format, after a colon and a space, and its
  argument an error. `errorf("start: %v", e)` makes a new error that is only a
  text.
- `e.message()`, `%v` and `main` (§3) give the context followed by what `Error()`
  says, which is called each time somebody asks.
- A type may have a field of type `error`, for what caused it. A pattern doesn't
  look into it by itself. A struct that embeds one has its `Error`, so it can be
  an error too and prints as that text.
- `error` is not an interface: a function `func f(e error)` is compiled once. It
  can be cloned and can't be compared. It is one pointer, so that `Result[void]`
  is one too.

### 4.3 Compile-time fields

`for f := range fields(v)` iterates the fields of a struct value `v`.
A `fields` call appears only in a range head.
The checker unrolls one round per field at instantiation time.
It checks the body once per round, as it checks a generic body once per
instantiation (§4).
In each round `f.name` and `f.tag` are string constants.
A func literal and a `defer` may use them. The loop variable and `f.value`
can't be used in a func; copy what is needed into a variable first. A `defer`
takes a copy of an `f.value` that is copy, as it does of any argument.
`f.tag` is the full tag as written, empty when the field has none.
As in Go, a byte of one (`f.name[0]`) is not a constant, and neither is what a
call such as `strings.Index` gives for it, though the compiler may work both
out: a guarded lookup compiles for every field.
`f.value` has the field type.
A receiver of any other type is an error at the call naming the type.
The receiver may be a value, a borrow, or a box of a struct type.
It is evaluated once, before the first round, as a `range` operand is.
A variable, a field of one, and what a box or a borrow among them holds are
named again in each round: nothing is evaluated, and a round that assigns one
changes what the later rounds see. Any other operand, such as an element or the
result of a call, stays borrowed for the loop, mutably if a round changes it.
Rounds bind the fields of the pointed-to value.
Type parameters are concrete at instantiation.
The rounds are the fields of the instantiated type.

The package that writes the loop computes the visible set.
The package that declares the type sees every declared field.
Any other package sees exported named fields only (§3).
A field outside the set has no round and is skipped silently on reads.
The set holds declared fields only in v1.
An embedded field is one field of its type (§4), with no promoted rounds in v1.
A nested struct is reached through its field type.
A generic helper ranging over `fields(f.value)` does this.

Reading `f.value` follows the ordinary field access rules (§5).
Moving a field out follows the ordinary move rules (§5 rule 11).
A type with a `drop` method exposes its fields by borrow only.
It cannot have fields moved out (§5, §6).
Assigning to `f.value` needs a mutable place.
It follows the ordinary assignment rules (§5).
Construction is a zero value plus assignment in the loop over a mutable value.
A receiver type with no zero value can't be constructed, because declaring one
without its fields is an error (§4). A loop may still assign its fields.

The variants of an enum have no such loop. A `match` with an arm for each
variant reads them, and names what each one holds.

A `match` arm may name a concrete type (§4.1).
It matches when that type is the subject type at instantiation.
This holds when the subject type is an enclosing type argument.
It also holds when the subject is `f.value` in a fields round, whose type
is concrete in that round.
The same holds when that subject type is an interface: an arm for a type the
interface can never hold is dropped, and the other arms test the value's type
when it runs, as usual.
An arm that names a box type, such as `w *W`, matches the box itself. Without
one, a boxed subject is matched by what it holds.
An arm for another type is still type-checked in that instantiation.
The checker drops it from the compiled body and keeps no dependency on it.
Exhaustiveness is judged on the live arms of that instantiation.
A generic helper called on `f.value` branches on the field type this way too,
but a helper call is not required: the round itself may branch on the type.
`switch` has no type arms (§6.1).

Instantiating a helper on a field type can reach the same instantiation again.
This happens through a reference to the enclosing type.
The checker records a new instance, keyed by its type arguments, before it
checks the body.
A later call for the same type arguments returns that instance.
A self-referential type therefore stops at the recorded instance.

```go
func writeUser(w mut Writer, u User) {
    for f := range fields(u) {
        _ = w.Write([]byte(f.name))
        writeValue(w, f.value)
    }
}
```

`json.Encode`, `EncodeIndent` and `Decode` stay compiler-generated in v1.
Moving them to `fields` loops is a later step.
The gate is parity on the `jsonparse` benchmark.
`bench/run.sh jsonparse` builds the compiler and prints the best time of its runs.
Run it on the current compiler, then repeat after the migration.
Accept no slowdown beyond the spread of repeated runs of the same build.
`jsonparse` hand-parses today and does not call `json`.
The migration step adds an encode and decode timing check beside it.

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
6. A struct or enum can hold a borrow: a field or payload of type `&T`, or one
   whose type has a borrow in it, such as `Option[&T]` or another such struct.
   The value then counts as a borrow of everything that its fields borrow, for
   as long as it is going to be used. So do an `Option`, `Result`, tuple, list,
   array, box or map with such a value in it, and a generic type of the program
   whose argument is one. The field itself isn't what is borrowed: `p.src[a:b]`
   borrows the text that `p.src` does, not `p`.
   A field can't hold a `&mut`. A list, array, map or box can't have `&T` itself
   as its element. A value that borrows can't be sent on a channel, be the result
   of a task, become an interface value, be captured by an `own func`, or be put
   in a container of the standard library such as `deque.Deque`; the errors
   suggest `.clone()`, which copies what a value owns and keeps what it borrows.
   A value can't hold a borrow of one of its own parts, as in `q.1 = Some(q.0)`:
   it could be moved, and the borrow would stay behind.
   A func type may have borrows in its signature anywhere.
   A func value that is owned or stored (in a struct, list, map or `own`
   parameter) never borrows, whatever way it got there, so a function may keep
   what it takes with `own` anywhere. Inside a closure, a func value taken out
   of a captured variable or a `mut` parameter (`replace`, `swap`) counts as one
   that borrows, unless it was in a list, box or struct.
7. A function may return a borrow (`-> &T` in the signature, written
   `func first(xs []User) &User`), and may store a borrow in a `mut` parameter
   that can hold one. What it hands on is worked out from its body, and from the
   bodies of the functions it calls. An argument and what the argument borrows
   are told apart: with a parser `p` that has fields `src &string` and
   `buf string`, a result made from `p.src` borrows the text, and one made from
   `p.buf` borrows `p`. The caller then keeps those sources borrowed for as long as the result, or the
   value it was stored in, is used. Returning a borrow of a local is an error.
   Where the body isn't known, because the call goes through a func value or an
   interface value, the result borrows every borrowed argument, and any argument
   may be stored in any `mut` one. For the standard library the signature
   decides: the result borrows what the arguments do, and the arguments
   themselves only if its type is written with a borrow, as in `&T`, or a func
   that is lent their elements makes it, as in `fold`. What a function stores in
   a `mut` parameter is there when it returns, so its source can't be changed
   later in that function either.
8. While a borrow is still going to be used, its source can't be moved,
   written or dropped, and can't be read either if the borrow is mutable.
   A borrow ends at its last use, not at the end of its block.
9. `xs[a:b]` and `s[a:b]` are borrowed windows. A window passed to a `mut []T`
   parameter is exclusive, whatever its bounds: two windows of one list can't be
   changed at the same time, even if they don't overlap. A window can't grow:
   `append`, `insert` or `reserve` on one through a `mut` parameter panics, and
   so do `replace(w, v)` and `swap(w, v)`, which would take the list away.
   For windows that don't overlap, `a, b := xs.split_at_mut(i)` gives `xs[:i]`
   and `xs[i:]`, and `for w := range xs.chunks_mut(n)` pieces of `n` elements.
   Such a window is a value that borrows `xs` exclusively. It can be indexed,
   ranged over, sliced, and passed as `[]T` or `mut []T`, but not resized or
   stored. `go f(w)` moves it into the task. The elements must be copied types.
   `parallel_mut(xs, f)` calls `f func(mut T)` on every element of any list.
10. Every local is assignable. Taking `mut` of a local needs no marker.
11. `move(x)` moves a local explicitly. `move(x.f)` takes the field `f` out of
    an owned local struct without a `drop` method and gives up `x`: its other
    fields are dropped, and `x` can't be used again until assigned.
12. `clone()` exists on every type whose parts can be cloned; it is generated.
    A type can declare its own, which other packages can call too. It can't return
    a borrow of the value it is called on, only what that value borrows.
13. `drop` runs by itself. Calling `x.drop()` is an error; `move(x)` as a
    statement, or a narrower block, ends a value early.
    Once a value has been moved on every path, the end of its scope drops
    nothing, so it no longer holds what it borrowed.

## 6. Expressions and statements

Go's operators and precedence, with these differences:

- Conversions `T(x)` between numeric types. `string(bytes)`, `[]byte(s)`,
  `string(r)` for a rune copy into new storage. Mixed numeric arithmetic is an
  error; untyped constants adapt.
- `s1 + s2` allocates a new string. `s += t` appends in place. `==`, `<` compare
  contents. `==` works on any `comparable` type (structs, enums, tuples, arrays
  of comparables, strings).
- `for _, x := range move(xs)` empties a list that isn't needed any more: each
  `x` owns its element, without a copy. `move(f())` works for a result. After a
  `break` the rest is dropped. (Any other list lends its elements to the loop.)
- `s[i]` is a byte, `len(s)` bytes. `for i, r := range s` yields runes.
- `x?` on `Result[T]` yields the value or returns the error from the function.
  On `Option[T]` it returns `None`. The function must return `Result`/`Option`.
- `match`:
  ```go
  area := match s {
      Circle(r)  => 3.14 * r * r
      Rect(w, h) => { x := w * h; x }      // a block's last expression is its value,
                                           // also when it ends in if .. else ..
      _          => 0.0
  }
  ```
  Patterns: variants (nested), literals, `a | b`, names, `_`, tuples `(p, q)`,
  structs `User{Name: n, ..}` or `Point{x, y}` (all fields, or `..` at the end
  for the rest; a type with a `drop` method can't have fields moved out),
  and guards `P if cond =>`. A guard can't change what is being matched. Must be
  exhaustive. Matching a place borrows from
  it; matching a temporary or `move(x)` gives owned bindings. Arms are
  separated by newlines or commas. A `match` arm of type "never returns"
  (`return`, `break`, `continue`, `panic`) fits any type.
- `User{Name: n, Age: a} := u` and `(a, (b, _)) := f()` declare the names of a
  struct or tuple pattern that always matches. As with `match`, the parts of a
  place are borrowed, the parts of a temporary or `move(u)` are moved out.
  `for _, (a, b) := range pairs` does the same for each element, or for a key.
- `if Some(v) := expr { } else { }` and `for Some(v) := expr { }` test one pattern.
- `if`, `for` (all Go forms, `range` over lists, arrays, strings, maps,
  channels and integers), labelled `break`/`continue`, `switch` (expression and
  condition forms, no fallthrough), `defer` (a call, run at function exit in
  reverse order), `++`, `--`, op-assignment, `a, b = b, a` on copy types,
  `swap(xs, i, j)` for lists.
- Enum variants are written `Shape.Circle(1.0)`; inside patterns, or when the
  expected type is known, `Circle(1.0)` is enough.
- `name: { .. }` is a block that `break name` leaves.
- `[...]T{..}` counts its elements. A constant key in a list or array literal
  sets the index, `[...]string{Red: "red", Blue: "blue"}`; the elements left out
  are zero.
- `Point{X: 1, Y: 2}`, `Point{1, 2}`, `[]int{1, 2}`, `[3]int{1, 2, 3}`,
  `map[string]int{"a": 1}`, `[]T{}`.
- A func literal can leave types out where the place it is used in tells them:
  `func(x) => x * 2` has the value of the expression as its result (none if the
  place wants none), `func(a, b) { .. }` has a body. The parameter types come
  from the parameter, variable, field or result it is given to. For a generic
  function they are worked out after the other arguments, so
  `xs.map(func(x) => x * 2)` and `xs.fold(0.5, func(a, x) => a + x)` work. If the
  result type isn't known either, the first `return` decides it. The names are
  those that aren't types: `func(int) { .. }` has a parameter without a name.
  There is no `?` in a literal whose result type isn't known.
- `func name(n int) int { .. }` inside a function declares a **local function**.
  It can call itself, but is only known below its declaration. It uses the
  variables around it as they are at each call, and a borrow of them lasts only
  as long as the call (or the task or `defer`): it is compiled to a function that
  gets them as extra parameters, called directly. Used as a value it becomes a
  borrowing closure. It can't have type parameters.
- Closures `func(x int) int { return x * k }` capture by borrow (copy types
  that the closure doesn't assign are copied). `own func(...) {...}` moves its
  captures in and may be returned or stored; a borrowing closure may not. So a
  list, map, field or `Option` of funcs never borrows, and an `own func` can
  capture it.
  A closure that changes what it borrowed is itself exclusive: it can't be
  copied into two tasks, or passed to itself. An `own` closure that changes its
  captures (also through a name bound by a pattern) can be reached from several places, so it is checked at run time:
  calling it while it is already running, in this task or another, panics. It
  can't return a borrow.
- `len(x)`, `cap(x)`, `make([]T, n)` (zeroed; a list has at most 1<<47 elements, more is a panic), `make([]T, 0, cap)`,
  `make(chan T, cap)`, `make(map[K]V)`, `make(map[K]V, room)`, `append(xs, a, b)` (takes and returns
  the list; how far it grows is up to the compiler, so don't rely on `cap`, which is the length for a
  window or a borrowed list), `min`, `max`, `panic(msg)`, `print`-family via `fmt`.

In `a[i]` and `a[i:j]` the index operands are evaluated before `a` is looked at,
so `xs[f(xs)]` sees the list as `f` left it.
`x*y + z` and `x*y - z` on floats may be computed with one rounding (a fused
multiply-add), also across statements and through a conversion such as
`float64(x*y)`, and when the compiler works out constants; which ones are depends
on the CPU and the optimiser. Nothing else is reordered.
As in Go: `min`/`max` of floats give NaN if any argument is NaN and put -0
below +0; index expressions on the left of an assignment are evaluated before
the value; `defer` evaluates a call's arguments when it runs (arguments that own
storage are borrowed until the function returns). A place that the deferred call
changes, such as in `defer swap(a[i], a[j])` or `defer replace(s.n, 7)`, is
changed where it is when the function ends: `defer` fixes its indices, its
shared references and the references that calls return, which are then borrowed
until the function returns. Its variables and fields are read when the call
runs. So a `&mut` reference or `*T` variable that the call goes through can't be
pointed elsewhere by assignment, `swap` or `replace` where that can run after the
`defer`, and no such variable can be gone through if a func literal or local
function does that to it. Nothing else is refused: a function given the variable
as a `mut *T` parameter can still point it elsewhere, as can an assignment to a
`*T` field on the way, and the call then finds its place in the new value. A
place that the call reaches through a method call, as in
`defer w.first().inc()`, borrows the method's whole receiver until the function
returns. In a function that has a `defer` in a loop, every deferred func literal, in the
loop or not, is kept until the function returns and copies the variables it
captures at the `defer`. So that it never sees an older value than it would when
reading at the end, what it reads of them can't be changed after the `defer` for
as long as the variable lives: the fields it reads, or the whole variable where
it uses it as a whole, as a method call does, and the whole of an array. The
variables that a `for` statement declares are new in each round. An `own func`
is not held to this: it takes its values where it is written, here at the
`defer`. A trailing comma may follow the last match arm.

Out-of-range index, slice bounds, integer division by zero, and unwrapping
`None`/`Err` panic. **A panic prints `panic: msg` and `file:line` to stderr and
exits with code 2.** It doesn't unwind or run defers. An `http.Server` can
be told to let it end only the request it happened in: see
[CONCURRENCY.md](CONCURRENCY.md#panics-in-handlers).

Discarding a `Result` from a call in statement position is an error; write
`_ = f()`. `_ = x` evaluates `x`: calls run and indexes are checked.

### 6.1 What Go has and Alloy leaves out

These are left out on purpose.

| Go | instead |
|---|---|
| `nil`, zero pointers | `Option[T]` |
| package variables, `init` | pass values from `main` |
| `(T, error)`, `v, ok :=` | `Result[T]` with `?`, `Option[T]` with `if Some(v) := ..` |
| named results, bare `return` | plain result types |
| `x.(T)`, `switch x.(type)` | `if v T := x`, `match x { v T => .. }` |
| method values and expressions `x.F`, `T.F` | `func(a) => x.F(a)` |
| `goto`, `fallthrough` | labelled blocks, `case a, b:`, local functions |
| `recover` | a panic ends the program; return a `Result` |
| `new(T)` | `&T{..}`, `box(v)` |
| channel directions | `chan T` |
| slices with a capacity `xs[a:b:c]` | windows never grow |
| `for i = range` with old variables | `for i := range` |
| range over a function | `gen(..)` |
| complex numbers | nothing |
| struct tags | only `json` and compile-time fields loops read tags (§4.3, §7) |
| `int \| float64` and `~T` in interfaces | `number`, `ordered`, `comparable` |
| dot and blank imports | the package's name |
| aliases with type parameters, methods on local types | a declared type |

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
  `remove(k) Option[V]`, `reserve(n)`, `keys()`, `values()`, `clear()`, `len(m)`.
  Iteration order is insertion order if nothing was removed; `remove` moves the
  last entry into the place of the removed one. A map holds at most 2^31 entries.
  Hashes have no secret or random part, so whoever chooses the keys can choose
  keys that collide, and then each operation takes time in proportion to their
  number: limit how many keys you take from an untrusted source.
- Option: `is_some is_none unwrap expect(msg) or(v) or_else(f) map(f) and_then(f)
  take ok_or(msg)`, and `cloned()` on an `Option[&T]`. Result: `is_ok is_err unwrap or(v) map(f) map_err(f)
  and_then(f) recover(f) context(msg) ok()`. `getOrElse` is an alias of `or`.
- Packages: `fmt strings strconv os io bufio net http math time sort errors sync args path
  rand unicode testing json log regexp os/exec os/signal crypto/tls
  ffi crypto/hmac crypto/sha256 crypto/sha512
  crypto/sha1 crypto/md5 crypto/aead compress/flate compress/gzip
  compress/zlib hash/crc32 encoding/hex
  encoding/base64 encoding/csv bytes slices maps container/heap
  container/deque container/set container/list text/tabwriter`.
- `errors.Is(e, NotFound)` tells what sort of failure an error is, whichever
  package it came from. The kinds are those of `errors.Kind`: `NotFound`,
  `Denied`, `Exists`, `Timeout`, `Cancelled`, `Closed`, `EOF` (the input ended too
  early), `TooLarge`, and `Other`. More may be added, so a `match` on one needs an
  arm for the rest. A type joins in with a method `Kind() errors.Kind`; an error
  of a type without one, or that is only a text, is `Other`. `errors.Of(e)` gives
  the kind, `errors.NewOf(Timeout, "..")` makes a text with one, and
  `errors.Has[os.Error](e)` tests the type (§4.2) inside a longer condition.
- `os.Error`, `net.Error`, `exec.Error` and `json.Error` hold what failed and
  where. Other errors of std are texts, some with a kind. The wording of an error
  is not promised ([STABILITY.md](STABILITY.md)).
- A standard-library function with a `// Deprecated: ...` comment warns at
  every call from another package; it still works. Removal follows
  [STABILITY.md](STABILITY.md). `crypto/sha1.New` and `crypto/sha1.Sum` are
  deprecated in favour of `crypto/sha256`.
- `sort()` on lists, `package sort` and `slices` order NaNs before every other
  number, as Go does; `slices.Max` and `slices.Min` give a NaN if there is one.
- Closing standard output, or dropping a `File` made from descriptor 1 with
  `os.NewFile`, writes out what `fmt` has buffered first.
- `regexp` is RE2 syntax without `\p`; bytes that aren't valid UTF-8 are not
  matched by `.` or by classes.
- `exec.Run` and `Cmd.Run` collect output; a non-zero exit is `Ok` with
  `Code` set (`Check()` makes it an error). `Cmd.Attach` shares the standard
  streams, `Start` gives pipes. Cancelling the scope kills the child of a
  blocked `Run`, `Attach` or `Wait`.
- `crypto/tls` loads the system's OpenSSL 3 at its first use; if that fails, the
  call returns `Err`. Programs that don't use it, or `http`'s client, don't
  contain it. TLS 1.2 is the least, with forward secrecy and authenticated
  encryption only; no renegotiation, compression or resumption. A client trusts
  `Config.RootCAs`, else the system's roots, and the certificate must name
  `Config.ServerName`, else the host dialled, as a subject alternative name. The
  end of a connection without close_notify is an `Err` of `Read`. `http` follows
  redirects between http and https, but not from https to http with a body.
  `Authorization`, `Cookie` and `Proxy-Authorization` are left out from the first
  redirect to another scheme or host on. Revocation is not checked.
- `time.Time` is a copy value: an instant since year 1, a monotonic reading and
  a location (`time.UTC`, `time.Local`, `time.FixedZone`). The zero value is
  year 1, UTC. `Format` and `Parse` take Go's layouts. A zone abbreviation that
  the local zone doesn't use parses as UTC.
- `log.Debug/Info/Warn/Error(msg, k, v, ..)` and `log.Print*/Fatal*/Panic*` are
  expanded like the `fmt` functions; lines go to stderr in one write. Arguments
  of a disabled level are not evaluated. `log.SetLevel` sets the level.
- `json.Encode`, `EncodeIndent` and `Decode[T]` are generated per type. A
  struct is an object of its exported fields (`json:"name,omitempty"`, `"-"`);
  the fields of an embedded struct count as its own by Go's rules, unless it has
  a name in a tag or `MarshalJSON`/`UnmarshalJSON` methods (these are not
  promoted: the field is a member under the type's name);
  keys match exactly, else ignoring ASCII case; unknown keys are skipped;
  missing ones leave the zero value, and are an error for a field without one.
  Maps are written in key order. `<`, `>`, `&`, U+2028 and U+2029 are escaped as
  in Go. A NaN or infinite float panics. `null` leaves a zero value. A
  struct field may be followed by a tag string; only `json` and compile-time
  fields loops read it (§4.3).
- Spellings kept from Go: `os.Args`, `os.Stdin`, `os.Stdout`, `os.Stderr` used
  as values call the function of that name. `m[k].append(v)` and
  `m[k] = append(m[k], v)` on a map of lists start from an empty list. The
  `Result` of `fmt.Fprint*` may be discarded. `os.Exit` never returns, like
  `panic`. `fmt.Fprintf(&b, ..)` writes to the builder `b`. `fmt.Append`,
  `Appendf` and `Appendln` write at the end of a `[]byte` and give it back,
  making no string on the way. They take the list over, as `append` does;
  `b = fmt.Appendf(b, ..)` also works where `b` is only borrowed for writing.
- `bufio.NewScanner`, `NewReader` and `NewWriter` borrow the file and keep a
  handle of their own (`File.Share`), so `defer f.Close()` still works.
- Tests: `func TestX(t testing.T)` in `_test.alloy` files, run by
  `alloyc test`, each in its own process with the package directory as the
  working directory. `t.Errorf`, `t.Fatalf` and `t.Logf` are expanded like the
  `fmt` functions. Tasks can share `t`. `t mut testing.T` is fine too.
- `t.Run(name, f)` runs a part of a test, `f`, with a `t` of its own, and returns
  whether it passed. What the part prints starts with its name. It is an ordinary
  call: parts run at the same time if tasks call it, as in `parallel`. `t.Fatal` and
  `t.Skip` in a part end the whole test.
- In the std tree that `alloyc` was built from, `alloyc test` loads the files of a
  std package from disk, with what only std may use. Anywhere else a package is
  the program's own, whatever its name, also in a copy of std. A release binary
  knows no std tree: to test std, build `alloyc` from it. The directory of a std
  package in another std tree (one with `prelude` and `embed.go`) is an error,
  since its tests would run the std inside `alloyc`.
- `t.Skip(why)` and `t.Skipf` end a test that can't be run here; `alloyc test` says
  how many there were, and why with `-v`. `t.TempDir()` makes a directory that is
  removed with the test.
- `t.Lock(names...)` waits until no other test of the run holds any of `names`, in
  any package, and holds them to the end of the test. `t.Alone()` waits until no
  other test runs, nor starts. A test makes one such call at most, or it panics, so
  that tests can't wait for each other in a circle. Waiting doesn't count for
  `-timeout`.
- `alloyc test` builds packages and runs tests side by side, as many as there are
  CPUs or `-parallel n` says, and reports them in order. A test passes only by
  returning: one that ends the program, with any status, has failed.
  `-timeout` stops a test after that long, by default a minute, and prints what
  it wrote. `-run name` picks tests; it is an error if no package has one.
  On Linux it also prints where the test and its tasks wait.
- What a test leaves in `os.TempDir()` is removed with it, however it ends. A test
  that leaves a program running fails, and the program is stopped. On macOS that
  doesn't hold for one that starts a session of its own.
- Tests that use the same file, where one changes it, or listen on the same port
  are a mistake, also in two packages and when all went well. `alloyc test` names
  them and what they share, and fails. It sees what Alloy code opens, makes, moves, removes,
  looks for or lists, but not what C code or other programs do. Tests that hold a
  `t.Lock` name in common, or one that has called `t.Alone`, may share from that call
  on. So may all with `-parallel 1`.
- A test that fails is run once more on its own at the end, if no more than 10 failed.
  If it passes then, `alloyc test` says so; it has failed all the same.
- `alloyc test -group` runs many tests in one process, one after another, which
  saves about 0.1 ms for each. Results are the same: a test that ends its process
  costs only itself. Tests that may call the program's own `extern` functions,
  change the directory, catch signals or start programs keep a process of their own.
- `alloyc test -orders n` runs each test with `ALLOY_SCHED_SEED` 1 to n, so with n
  orders of its tasks, until it fails in one. It prints the command that runs the
  test in that order again. A test whose tasks leave no choice runs once.
  A property check (`t.Check`) spreads its inputs over the n orders, and its
  replay token holds the order along with the input.
- `alloyc test -sanitize` and `-sanitize=thread` build the tests as `--sanitize` does
  a program. Each test gets a new process, so that leaks are laid to the right one.
- Tests are built with `-O0`, which is quickest, unless `-O` is given. Without
  `-O` a package whose tests call `t.MaxAllocs` is built with `-O1`, as `-O0`
  keeps allocations that optimised code doesn't have. `t.MaxAllocs(limit, f)`
  fails the test when `f` allocates more than `limit` times, and names the line
  of the first allocation over it, or the line that called into std for one
  there (on Linux, without
  `-sanitize`).
- Benchmarks: `func BenchX(b mut testing.B)` does its work `b.N` times and is
  timed by `alloyc test -bench name` (`.` for all; `-benchtime`, default 1s;
  `-O3` unless `-O` is given), one at a time, after the tests pass.
  `testing.Keep(v)` counts v as used and `testing.Opaque(n)` hides a constant
  from the optimiser. `b.StartTimer`, `StopTimer`, `ResetTimer`, `SetBytes`,
  `Errorf` and `Fatalf` work as in Go. There is no coverage report.

`fmt.Println`, `Print`, `Printf`, `Sprintf`, `Appendf`, `Eprintln`, `Eprintf` and `errorf` (`%w`: §4.2) are
expanded at compile time from the static argument types. The format string
must be a constant. Verbs: `%v %d %s %q %x %X %o %b %c %t %f %e %g %p %%` with width,
precision, `-`, `0`, `+`. A `*` width or precision beyond a million is written as
`%!(BADWIDTH)` or `%!(BADPREC)`. A float is written with as many decimals or
digits as are asked for, as in Go; `strconv.FormatFloat` panics past a million.
On a list or array of numbers, bools, strings or values with a `String` method
(or lists of those), a verb other than a plain `%v` or `%s` applies to each
element, as in Go (`%q` of `[]string` is `["a b"]`, `%3d` pads every number),
except that `%x`, `%X` and `%q` take a `[]byte`, `[N]byte` or other list of a
byte type as one string. Elements with a `String` method don't take `%x` or `%X`
(except bytes). A width on a list of anything else, such as structs or maps,
pads the whole list, not its fields.
Structs, lists, maps, enums, Options print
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
  `.clone()` adds a handle, `a.same(b)` tells whether they share a value.
  `Mutex[T]`: `mutex(v)`, `m.with(func(v mut T) { .. })`, which returns what the
  func does (never a borrow of `v`), `m.get()` for a copy and `m.set(v)`.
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
optimise the library like user code. Names that start with `__` are also shared
between the packages of std.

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
  so this is the one place where a program can break memory safety. A module that
  a program depends on can only do so if the program's `alloy.mod` has an
  `allow-c` line for it (docs/PACKAGES.md). Numbers, `bool` and distinct types of
  those such as `ffi.Ptr` are passed and returned as they are; `string` and
  `[]T` of those become a pointer and a length, and so does `mut []T`, whose
  elements C may write; `mut T` of those, or of a struct
  or array of them, a pointer. Nothing else can cross. Don't
  declare one that takes `...` in C, such as `printf`: on some systems
  (macOS on arm64) it finds its arguments elsewhere. Close a
  descriptor that `os` or `net` gave out with its `Close`, not with C's `close`:
  the scheduler must know that the number is free again.
- `func [T any] (s mut []T) append(v own T)`: type parameters before the
  receiver let the prelude add methods to built-in types.

## Source layout (`alloyc fmt`)

One style, applied from the tokens: it never changes them, keeps comments and
the author's line breaks, and is stable after one run. Indentation is tabs;
runs of blank lines become one; struct field types, `const` and composite
literal values and trailing comments are aligned in neighbouring lines. The
space around an arithmetic operator or a slice colon may be left out on both
sides to show what binds tighter (`a*b + c`, `x[i+1 : n]`).

## Stack traces

After the message and the line of a panic comes `stack trace:` with the Alloy
functions it happened in, innermost first, inlined ones included, each with
`file:line` (Linux, unless built with `--sanitize`; elsewhere there is only the
message and its line). `ALLOY_BACKTRACE=0` in the
environment leaves it out. A tail call may leave its caller out. `-g` also
describes variables and types for a debugger.
