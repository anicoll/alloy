# Compiler and runtime problems seen from the corpus

No open compiler bug is reproduced by the corpus at the time of writing.

- Runtime: valgrind doesn't know the coroutine stacks (no
  `VALGRIND_STACK_REGISTER`), so every program with tasks reports false invalid
  reads. `ALLOY_MEMCHECK=valgrind` therefore skips those programs.
- Spec gap: `%v` prints maps in insertion order; Go sorts by key.

Known differences from Go found by internal/difffuzz:

- `%q` prints unprintable runes above U+009F as they are; Go writes `\u`/`\U`.
- Width and flags on a struct, list or map pad the whole text; Go pads each part.
- `defer` of a value that owns storage keeps borrowing it, so a later change is
  rejected.
