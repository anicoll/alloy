# MIR conventions

What package lower emits beyond the comments in `mir/mir.go` and the invariants
in CONTRACTS.md. own, opt and codegen rely on these.

## Constants and pointers

- `mir.FnSym` (in mir/print.go) as the Const of a `rawptr[byte]` operand is the
  address of that function. **A function referenced by FnSym needs the C calling
  convention** (task entry points `X$task`, and whatever std takes with FnPtr).
  The HIR op FnPtr never reaches MIR.
- Const nil means all-zero bytes of the type. It is used to zero scopes, array
  repeats, defer temporaries, and empty lists. **Drop glue must accept a zero
  String, List, Func and a zero enum.**
- A Const string has type `string` or `&string`.

## Calls

- `Call.Dst` of a void or never callee is a local of type Void (local 0 if the
  function returns nothing). Never calls are followed by Unreachable; a Never
  function keeps type Never on local 0.
- A closure body takes its env (`rawptr[byte]`, pointer to the tuple of
  captures) as last parameter. `Sym$shim` adapts a plain function to that.
- `FuncVal.Env` is: a `&(captures)` Ref to a frame local (borrowing closure; the
  loans in that local flow into the func value), a `rawptr[byte]` (own closure,
  with `EnvDrop` = `envdrop$N(env rawptr[byte])`), or a null constant.
- `alloy_main() int32` is `Program.Main`. It needs external linkage.
- Runtime functions are extern Funcs; std declarations of the same name win and
  arguments are cast to them.

## Rvalues and intrinsics

- HIR BoxNew: `mem_alloc`, `ptr_store`, Cast rawptr to `*T`. Freeing a box
  shell: `Cast{move box -> rawptr}`, `mem_free(p, 1)`, then Forget.
- HIR ListLit: `mem_alloc`, `ptr_store` per element, `list_from_raw`.
- `ptr_of`, `ptr_add`, Cast of a Ref: **own: the result of `ptr_of(ref)` still
  points into the borrowed local**, but raw pointers aren't tracked.
- Signed MIN / -1 and over-wide shifts have no check in MIR.

- After opt a box or an own closure's environment may be a frame local
  (`opt/frame.go`): the owner points at it through `ptr_of`, `drop b` has become
  `drop *b` (nothing if there is nothing to drop), `EnvDrop` is `envdrop$N$frame`
  or empty, and StorageDead of the storage stands where the block was freed.

## For own

- Drop is emitted wherever a value may be initialised, including on locals that
  are never initialised on that path or were already moved.
- StorageDead is emitted for variables, params taken by value, and temporaries
  that are dropped or borrowed. There is no StorageLive: a local in a loop is
  dead and then assigned again. A loan taken through a deref of a Ref local
  does not end at that local's StorageDead. `&` params get no StorageDead.
- `Hold{Holder, Args}`: the args are listed as OpCopy even for `&mut`; they are
  not reads or moves. The holder is a scope local (released at `Keep` of it,
  after `rt_scope_join`), or the Func local of an own closure.
- A scope local is assigned zero, then passed to `rt_scope_init` through
  `ptr_of(&mut scope)`. It is a `[8]uint` named "scope"; align it to 16.
- Match arms that move parts out of the scrutinee temporary drop the rest
  (projection Drops) and then Forget it.
- A match on a place holds a borrow of it until all guards that can still run are
  done (`Keep` after each guard), so a guard can't change the tag under a binding.
- A `Window` with Mut writes a list header with cap 0 into a temporary: the
  library must take cap 0 with elements as "can't grow" and never free it.
- Moves out of projections also happen for tuple destructuring and in task
  trampolines (followed by Forget of the tuple).

## Flow

- If.Likely is set from likely/unlikely, cold match arms, and branches that only
  reach a panic. Block.Loop marks loop headers.
- Unreachable blocks and empty gotos are removed.
- `lower.LowerDiag(p, d)` reports unsupported constructs; `lower.Lower` turns
  them into a Panic without a message to the user at compile time.
- ScopeCurrent never reaches MIR: it becomes a Cast of the `ptr_of` of the
  innermost scope local, or a null constant.

## Copies made by opt/inline.go

- `ast.Pos.In` is nil on code of the function itself. On a statement or local that came from
  another function it names that function and the position of the call, which may lie in a copy too.
  Passes that move or duplicate statements keep the whole `Pos`; codegen makes `inlinedAt`
  debug locations from it.
- A shared or mutable borrow parameter of the callee has no local in the copy if the borrow was
  made only for the call: its uses name the borrowed place instead.
- `noalias` of the callee's parameters isn't carried over. The inliner only takes callees where it
  says nothing: those that store nothing through a borrow, and those with one parameter that
  leads to memory. Allowing more needs alias scopes per copy.
