# HIR conventions

What package check emits beyond what the comments in `hir/hir.go` say. Lowering
relies on these. Kept current by the checker's author.

## Additions to hir.go

- `Let.Extend`: Temps in Init live to the end of the enclosing block, not of the
  statement (`line := read().trim()` borrows from the unnamed result of `read`).
- `LetTuple{Locals, Init}`: `a, b := f()`. Evaluate Init, move each part into its
  local; nil local = drop that part now. The only form of tuple destructuring
  outside Match.
- `Arm.Cold`: the error arm of `?`. Make the branch unlikely.

## Evaluation order

- **Call arguments are evaluated left to right, except that every argument that
  is a `Borrow{Mut: true}` is taken last**, after all other arguments were
  evaluated. `xs.append(len(xs))` and `s.push(s.items[0])` need this.
  (Rust calls it a two-phase borrow.) The same holds for intrinsic arguments.
- `Assign`: Value first, then Place (its index operands, bounds check), then drop
  of the old value, then the store.
- Index operands that can change something (calls) are evaluated before the place
  they index, for reads and writes.
- `Defer{Call}`: arguments are evaluated at the `defer` statement, **except
  `Borrow` nodes** (also those in `Closure.Captured`), which are taken when the
  deferred call runs. Otherwise `defer f.close()` would lock `f` for the whole
  function. A `Defer` never stands inside a loop: a function with a `defer` in a
  loop gets a hidden list of closures and a single `Defer` that runs them. It can
  be under an `if`/`switch`/`match`, so it needs a flag there.
  Defer.Call is always a `*hir.Call`; anything more complex (`defer func(){..}()`,
  `defer fmt.Println(..)`) is a call of a generated function whose arguments are
  the captured variables. A result is dropped.

## Values and places

- A place never stands where a value is expected; it's always under Copy, Move,
  Borrow, Window, or it is the X of Match (not ByMove), Field, Index, Deref.
- `Move.Place` is a Var, or `Deref(Var b)` with b an owned Box local: move the
  content out and free the shell (MIR invariant 3).
- A `Const` can have type `Ref(String)` (static bytes) or `String` (cap 0).
- `Repeat{X: nil}` is "all zero bytes" of **any** type, also a null RawPtr and,
  in `select`, a not yet written slot that is later Forgotten.
- `ListLit` without elements doesn't allocate.
- `Conv` between equal types is possible (`int64(x)`): a no-op.
- The null RawPtr is `Repeat`; `ptr_is_null(p)` is `Binary "=="` on RawPtr.
- The same HIR node can be reachable twice (op-assignment uses a place for the
  read and the write). Don't mutate HIR while lowering.
- `BlockExpr` with type Never and no Value ends in Return, Break or Continue, or
  a Never call. A Match arm of type Never fits any Match type.
- `BlockExpr` locals live to the end of the BlockExpr, Value included.
- Void: `BlockExpr{}` with type Void is the void value. Void arguments, locals,
  payloads may appear in generic code and vanish. `Ok` of `Result[void]` has no
  payload types.

## Match

- Match statement = `ExprStmt{Match}` with type Void (or Never).
- Not ByMove: X is a place. ByMove: X is a value. If it is a value of a copy type
  it is still ByMove, with BindCopy bindings.
- ByMove can also contain BindRef under a DerefPat (looking into a Box or a Ref):
  the matched temporary must live until the arm's body is done, and only then are
  the parts that were not taken dropped.
- Matched ints/bools/floats use ConstPat, strings ConstPat with Eq. Always
  Exhaustive = true: `if Some(x) := ..` gets an explicit `_` arm.
- Temps in X live as long as the whole Match.

## Calls and closures

- `go` never uses `Go.Ptr`: `go func(..){..}(..)` becomes a plain Fn whose
  parameters are the captures followed by the parameters, and a call of a func
  value goes through a small generated wrapper. Task arguments with borrowed
  temporaries are passed owned to a wrapper too.
- `go f()` as a statement is `ExprStmt{Go}`: drops the Task handle.
- A func literal that captures nothing is a `FuncRef`.
- Borrowed captures inside a closure body are read as `Deref(Var cap)`.
- An `own func` can assign to what it captured, and the change is there at the
  next call (`n++` in a counter): captures are places in the environment, not
  copies made at entry. It never moves out of its captures, and the environment
  is dropped by the closure's envdrop, not by the body.
- `Program.Main`: `func main()` itself, result Void: exit code 0. When main returns
  `Result[void]` it is a generated wrapper with result **Int32**, the exit code.
- `HasGo` is false when every `go` is inside a `scope { }` block.

- Deferred func literals capture the function's top-level variables by borrow,
  copy types too, so they see the last value.
- Closure bodies are in `Program.Funcs` like any other function.
- `Func.Guarded`: an own closure that changes a capture. Its environment ends with
  a busy word, and the body is wrapped in `rt_closure_enter`/`rt_closure_leave`.
- A Func value passed to an `own` parameter, stored or returned never holds a
  borrow; the checker rejects those that would.

## Operators

- Shift count: either a constant in 0..width-1, or a uint64 value of any size.
  A count >= width must give 0, or the sign fill for a signed `>>`.
- `ptr_ref(p)`, `ptr_mut(p)` become a Borrow of `Deref(p)` with p a RawPtr value.

## Select

- `rt_select(cases rawptr, n, hasDefault)` gets an array of the struct
  `rt_select_case`, filled with pointers to local slots. Received values are
  loaded out of the slot, sent values that were taken are forgotten.

## Loops

- `return`, `break` and `continue` may leave a `Scope`: it waits first.

- `continue` runs Post. Loop.Cond can be a BlockExpr (map ranges).
- `BlockStmt{Label}` is the target of `break` in switch and select.
- Element access in `for _, x := range xs` is `Index{Unchecked: true}` on a hidden
  `Ref(List)` local.

## Requirements on the prelude

- The first field of `Chan[T]` is the runtime handle, a rawptr (`select` reads it).
- `Shared[T]` has `get() &T`, used for auto-deref.

## Interface values and constant tables

- An interface type is a `Struct` with `Named.Iface`; its stubs (`I.m`) call
  through the vtable. `Program.VTables` lists the thunks, `Program.Tables` the
  constant arrays. Intrinsics `IfaceMake`, `IfaceRef`, `IfaceMethod` and
  `StaticRef` refer to both by index.
