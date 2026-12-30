# Changelog

All notable changes to the Alloy language and `alloyc`. Breaking changes
come first in each release, each with how to update the code. See
[`docs/STABILITY.md`](docs/STABILITY.md) for what a version number
promises.

## [Unreleased]

### Changed

- `alloyc test` uses every CPU: it builds packages side by side and runs as many
  tests at once as there are CPUs. The tests of `examples` take 2.3 s in place of
  14.4 s after a change. Tests that need the ones before them, or that use the same
  file or port, need `-parallel 1`, which was the default.
- `alloyc test` fails if two tests use the same file or port, unless `-parallel` is 1,
  and names both. Give each its own, or have both call `t.Lock` with the same name. A
  test that fails is tried again on its own, to tell whether others got in its way.
- `alloyc test` builds with `-O0` in place of `-O1`. Give `-O1` to `-O3` if tests
  that compute a lot got slower.
- A test that ends the program fails, also with `os.Exit(0)`. It used to pass, even
  after `t.Error`.
- `alloyc test -run name` fails if no package has such a test.
- `alloyc test` refuses a std package in a std tree that this `alloyc` was not built
  from, instead of testing the copy inside `alloyc`. Build `alloyc` from that tree.
  A package of your own that has the name of one of std is tested as your own.
- A test that `-timeout` stops prints what it had written and, on Linux, where it
  and its tasks were.
- What a test leaves in `os.TempDir()` is removed, also after `t.Fatal` or a panic.
  A program that a test leaves running is stopped, and the test fails.
- `alloyc test -group` runs many tests in one process, one after another. It helps
  packages with thousands of small tests.
- `defer` evaluates the indices of a place, and shared references, when it runs. Pointing
  a `&mut` reference or a `*T` variable elsewhere after a deferred call that uses it is
  an error.

### Added

- Tests take `t testing.T`, which tasks can share; `t mut testing.T` still works.
  `t.Run(name, f)` runs a named part of a test, at the same time as others inside
  `parallel`. `t.Skip` and `t.Skipf` say that a test can't be run here. `t.TempDir()`
  makes a directory for the test. `t.Lock("name")` keeps tests that use the same
  thing apart, in all packages, and `t.Alone()` keeps all others away.
- `alloyc test -orders n` runs each test in n orders of its tasks and prints how to
  see a failure again. `alloyc test -sanitize` and `-sanitize=thread` build tests with
  the sanitizers.
- `math/big`: arbitrary-precision integers, `Int` only, for the places that
  need exact arithmetic past 64 bits. It is a value holding its limbs as a
  `[]uint64`, and the arithmetic methods overwrite the receiver
  (`z.Add(x, y)`) with fresh limbs. The receiver can't also be an operand:
  write `sum.Add(sum.clone(), x)`.
  It covers `Add`, `Sub`, `Neg`, `Abs`, `Mul`, `Quo`/`Rem`, `Div`/`Mod`
  (Euclidean), `Exp`, `ExpMod`, `GCD`, `ModInverse`, `ProbablePrime`, parsing
  and formatting in bases 2 to 36, and conversion to and from `int64` and
  `uint64`. Division by zero and the other damaged inputs panic, as in Go;
  `SetString` returns an `Err` for text it can't read. A 2048-bit `ExpMod`
  takes about 20 ms. The loops are variable-time, so prime generation and
  private-key work built on it need a timing review before they are trusted
  with secrets.
- `math/big.Rat`: arbitrary-precision rationals a/b, always reduced with
  a positive denominator and zero as 0/1, built on `Int` above. It covers
  `SetInt`, `SetInt64`, `SetUint64`, `SetFrac`/`SetFrac64`, `SetFloat64`
  (exact), `SetString` in base 10 only (fractions a/b and decimals with
  exponents; other bases, spaces and underscores are refused), `Add`,
  `Sub`, `Mul`, `Quo`, `Inv`, `Neg`, `Abs`, `Cmp`, `Sign`, `IsInt`,
  `Num`/`Denom` (which return copies), `String`/`RatString`, and
  `Float64`/`Float32`/`FloatPrec`. A zero denominator or divisor panics,
  as in Go. The loops are variable-time, like `Int`'s.

- `math/big.Float`: fixed-precision floating point, sign × mantissa ×
  2**exp, with the six Go rounding modes and accuracy reporting. It is a
  value like `Int`, with `mut` methods that overwrite the receiver into
  fresh limbs, and covers `Add`, `Sub`, `Mul`, `Quo`, `Neg`, `Abs`, `Cmp`,
  setters (`SetInt`, `SetInt64`, `SetUint64`, `SetFloat64`, `SetString`,
  `Parse`, `SetPrec`, `SetMode`, `SetMantExp`), `Text` in formats
  'b', 'e', 'f', 'g' and 'x', and conversion to and from `int64`, `uint64`,
  `float32` and `float64`. Zero keeps its sign and there are infinities;
  division by zero yields an infinity, as in Go. At precision 256 an
  `Add` and a `Mul` take about 100 ns.

- `drivers/sqlite`: the SQLite driver gains transactions. `Begin` on a
  `DB` starts one, a nested `Begin` on a transaction is a savepoint
  inside it, and dropping a transaction that was neither committed nor
  rolled back rolls it back. A `Tx` borrows its `DB`, and a nested one its
  parent, so neither can be used after the other has ended. Once SQLite has
  ended a transaction by itself, its `Tx` gives errors. See [`drivers/sqlite/README.md`](drivers/sqlite/README.md).
- A SQLite driver, `github.com/anicoll/alloy/drivers/sqlite`: `Open`, `Exec`, `Query` and `QueryRow` over the C library through `ffi`, with typed parameters (`sqlite.Value`) bound to `?` placeholders and typed row getters. It keeps the statements it used last, and `QueryRow` stops at the first row. Methods that run a statement take the `DB` as `mut`, so two tasks can't use one at once. It is a dependency, not part of the standard library, so a program that uses it needs `link sqlite3` (in the driver's `alloy.mod`) and an `allow-c` line, and the SQLite development files installed. See [`drivers/sqlite/README.md`](drivers/sqlite/README.md).
- Property tests: `t.Check(func(g mut testing.Tape) { .. })` runs a test on 100
  inputs that it draws from `g`, edge values among them. A failing input is made
  smaller, and the report has a token for `alloyc test -run name -replay token` to
  run it again, also for an input that hangs.
- `t.MaxAllocs(limit, f)` fails a test if `f` allocates more often than that, and
  names the line on Linux. Without `-O`, a package that calls it is built with `-O1`.
  `alloyc test -bench` reports allocations.
- `for f := range fields(v)` goes over the fields of a struct when compiling, with
  `f.name`, `f.tag` and `f.value`, each round with the type of its field, and can
  assign them. `variants(v)` does so for an enum, to read it. See
  [`docs/SPEC.md`](docs/SPEC.md) §4.3.
- `os.Mmap` and `File.Map` map a file into memory, to read it without a copy.
  A write to the file can change the bytes, and shortening it can stop the program.
- `ALLOY_MIRROR` names an https mirror that `alloyc` asks for exact versions of
  modules before their repository. A wrong value is an error. See
  [Mirrors](docs/PACKAGES.md#mirrors).
- `alloyc doc -uses`, `alloyc doc` and the editor's hover show which services, such as
  files or the network, a function was found to use, and through what. `-against FILE`
  compares the listing with an earlier one.
- `alloyc doc` says what the result of each function of your own package borrows,
  and what the function keeps of its arguments. `alloyc doc -lends` lists that, and
  with `-against FILE` compares it with an earlier listing, for libraries. See
  [`docs/STABILITY.md`](docs/STABILITY.md#what-a-function-borrows).
- Structs and enums can hold a borrow, as in `type Token struct { text &string }`,
  so a parser needn't copy the text it cuts up. Such a value counts as a borrow of
  what its fields borrow. `&mut` in a field stays an error. The value can't go into
  an interface value, a channel, a task's result, an `own func` or a container of
  the standard library.
- The borrow checker works out from a function's body what its result borrows, and
  accepts more programs. `func cut(s string, prefix string) &string` borrows only
  `s` if that is all it returns a piece of. A function may also store a borrow in
  a `mut` parameter that can hold one, such as `ts mut []Option[&string]`.
  Changing what the body of an exported function returns can now make its callers
  fail to compile, and the error says where the borrow comes from.
- Errors that code can tell apart: a value of any type with a method
  `Error() string` becomes an `error`, and a type pattern reads it back, as in
  `if b BadLine := e`. `context`, `errors.Wrap` and `errorf("..: %w", e)` add text
  and keep what the error is. See [`docs/SPEC.md`](docs/SPEC.md) §4.2.
- `errors.Kind`, with `errors.Is`, `Of`, `NewOf` and `Has`, tells what sort of
  failure an error of std is: a file that isn't there from one that may not be
  read, a timeout, input that ended too early. `os.Error`, `net.Error`,
  `exec.Error` and `json.Error` have fields for what failed and where.
- An interface `I` that asks for `clone() I` is implemented by every type that
  can be cloned, not only by those that declare such a method. The same goes for
  `I` as a constraint.
- `ServeTLS` and `ListenAndServeTLS` of `http.Server` speak HTTP/2 to clients
  that ask for it, with the same handlers. `Server.HTTP2 = false` turns it off.
  `MaxConns` then limits connections, each with up to 100 requests at once.
- `http.Client.HTTP2`: https requests to a server that agrees to HTTP/2 share a
  connection. `Do`, `Open` and `Upload` behave as before. It is off unless set.

- `http.Server.MaxConnsPerIP`, off by default, limits the connections that one
  address may have at once. When all of `MaxConns` are taken, a new connection now
  gets the place of the one that has been idle longest, instead of waiting for it
  to time out.
- `crypto/pbkdf2`: PBKDF2 (RFC 8018) over `crypto/hmac`, with any of the hashes
  `hmac` accepts. `Key` takes a new hash, as `hmac.New` does, and is a `Result`:
  a non-positive iteration count or key length is an `Err`. This is the first
  step of SCRAM-SHA-256 logins, as PostgreSQL and MongoDB use.
- Shape patterns: a match on a type parameter's value or `f.value` can ask for
  `s struct`, `xs []_`, `m map[_]_` or a generic type such as `o Option[_]`. An
  arm that doesn't fit the type isn't checked, so one generic function can go
  over any value.

### Fixed

- `go` or `defer` of a builtin that changes its argument, as in `go delete(m, k)`,
  made the compiler drop all errors in the function and build it, data races
  included. Code with such a line can now have errors that it always had.
- With optimisation, the sum of two `int8`, `int16` or `int32` values that wraps
  could be divided wrongly.
- A value that has been moved no longer holds what it borrowed until the end of its
  scope, also if its type has a `drop` method.
- The compiler and the language server no longer crash on a `match` arm for a variant
  that doesn't exist, an `if` without a condition, a function in a constant, or a
  constant of a type that holds itself in a list. The language server shows the
  syntax errors of a file also when checking it fails.
- A deferred `swap` or `replace` on an `int`, or another type that is copied, changed a
  copy and not the place it was given.
- `defer` in a branch with an owned or indexed argument is no longer refused as used
  before it has a value.
- A deferred call in a loop on a temporary, such as `defer open(i).close()`, makes the
  temporary at the `defer`, and may take ownership of it.
- A recursive local function that reaches a shadowed variable through another local
  function no longer causes an internal compiler error.

### Changed

- **Breaking:** `message()` of an `error` returns a string of its own, where it
  returned a borrow. A function that returns `e.message()` as `&string` must
  return `string`, and one that keeps it in a variable that holds borrows must
  make that a `string`. `.clone()` after it is no longer needed.
- **Breaking:** `errors.Is` takes an `errors.Kind` instead of another error, whose
  text it compared: write `errors.Is(e, NotFound)`, or a type pattern.
- `net.IsTimeout` and `net.IsCancelled` go by the kind of an error, not by how its
  text ends. They now know the errors of `time.WithTimeout` and `os/exec` too. An
  error of your own that is only a text ending in "i/o timeout" is no timeout any
  more: make it with `errors.NewOf(Timeout, "..")`.
- `bufio` says why a read failed, not only that it did.
- `%w` in `errorf` must come last in the format, after a colon and a space, and
  take an error. It was the same as `%v`: write that to put in only the text.
- `http` is stricter where two programs on one HTTP/1.1 connection could read it
  differently. The server refuses with 400 a malformed `Host`, malformed
  trailers, and a chunked body that spends far more on framing than on data. For
  a request with a whole URL as its target, `Host` is that URL's.
  `Connection: close` holds whatever else is said about the connection. One empty
  line before a request is skipped.
- `http.ResponseWriter.WriteHeader` and `Error` refuse a status below 200, which
  clients take for an interim response and go on waiting: the status is then 500.
  A 205 is sent without its body.
- `http.Client` doesn't use a connection again after a 101, nor if any
  `Connection` header of the response says `close`, and gives up after 32 interim
  responses. It checks chunked bodies as the server now does.
- A response that a handler flushes in pieces of up to 64 KB takes half as many
  system calls: the head goes with the first piece, and each piece in one write.
- A field with a `&mut` in it is an error in every form, such as
  `Option[&mut int]` or in a struct type without a name. A channel of values that
  borrow is an error where its type is written; it used to be one inside the
  library.
- A tuple, list or other value that borrows can't hold a borrow of one of its own
  parts, as in `q.1 = Some(q.0)` or `xs[0].1 = Some(xs[1].0)`. Such programs were
  accepted, and read freed memory once the value had moved. Keep the two in
  separate variables, or store a copy made with `.clone()`.
- A borrow stored through a window from `split_at_mut` or `chunks_mut`, as in
  `w[0] = Some(s)`, counts as a borrow that the list holds, and a task that is
  given two func variables can no longer swap a closure into the one that lives
  longer. Both were missed, so the program could read freed memory.
- A closure that changes what it borrowed can be called by one place at a time
  also when it is reached through a tuple, as `h.1()` with `h := (1, &f)`. Two
  copies of `h`, or two tasks, could change the same variable at once. The same
  holds for one that `append`, `replace`, a window or a `mut` parameter put
  there, and for one passed to a method of an interface value or reached by
  `parallel_mut`. So `h := hs[0]` of such a list has it for itself until its last
  use: call `hs[0].1()` instead.
- `strings.Fields` and `strings.TrimSpace`, and those of `bytes`, cut at all the
  white space that `unicode.IsSpace` knows, as in Go, not only ASCII's.
- On a list or array of numbers, bools, strings or values with a `String`
  method, a verb with a width or flags, and `%q`, `%x`, `%d` and the other verbs
  for numbers, apply to each element, as in Go: `%5d` used to pad the list as a
  whole. Lists of structs or maps without a `String` method are padded as a
  whole still. `%x`, `%X` and `%q` of a list or array of bytes give one string.
  Most of these were compile errors.
- `%.2q` cuts the string before quoting it, a precision counts bytes that aren't
  UTF-8 as one each, and `% f` of +Inf is ` Inf`, all as in Go.
- A float precision above 100 gives all the digits, in `fmt` and
  `strconv.FormatFloat`, which used to stop at 100 without saying so.
  `strconv.FormatFloat` panics on a precision over a million.
- `alloyc check` reports errors about moves and borrows in every function of your
  own packages, as it did for types. It left out those that `main` never calls:
  in a library, nearly all of them. Code that passed before can now have errors,
  and a library takes longer to check. Functions that are generic or have a parameter of an interface type are
  still left out if your packages don't use them.
- `alloyc check` refuses an `extern func` with a type that C doesn't have, such as
  `own string` or `[]string`, and one that is a method or has type parameters.
  Pass text as `string`, which C gets as a pointer and a length, or as
  `ffi.CString`'s `Ptr()`. `mut []T` now passes the elements and their number;
  it passed the address of the slice itself.
- A struct of std that has something to close, such as `os.File` or `net.Conn`,
  can't be written as a literal that leaves out its hidden fields: `os.File{}`
  was standard input by accident. Write `os.Stdin()`, or use an `Option` for a
  value that comes later.

### Added

- `http` bodies can be read and written piece by piece. On the server,
  `Server.HandleStream` gives a handler the request body as an `io.Reader`, and
  the timeouts of such a route are for each read and write. On the client,
  `Client.Open` returns once the header has arrived and `Client.Upload` sends a
  body from any `io.Reader`; both give a `StreamResponse` to read from.
- `fmt.Append`, `Appendf` and `Appendln`, which format onto the end of a
  `[]byte` without making a string first.
- `os.File.SyncData`: `fdatasync`, which leaves metadata such as the time of the
  last change unwritten. On macOS it is `fsync`.
- A dependency can call C if the main module's `alloy.mod` has an `allow-c` line
  for it, which no other permission includes. `link NAME` in `alloy.mod` links an
  installed C library, for the main module's own `extern func` too, and the new
  package `ffi` passes text and addresses. See
  [Calling C](docs/PACKAGES.md#calling-c).
- Packages from other git repositories, each at a fixed version: `alloy.mod`
  and `alloy.sum`, `alloyc get` and `alloyc mod init`, `download`, `tidy` and
  `verify`. See [`docs/PACKAGES.md`](docs/PACKAGES.md). Programs without an
  `alloy.mod` build as before. Projects share the downloaded versions, also when
  a repository is gone.
- A dependency can use files, the network, other programs and so on only if an
  `allow` line in the program's `alloy.mod` says so. See
  [Permissions](docs/PACKAGES.md#permissions).
- Error messages show control characters as `\x1b` instead of sending them to
  the terminal.
- `http.Server.Compress`, off by default, makes the server gzip text, JSON and
  similar responses for clients that accept it.
- `crypto/aead`: authenticated encryption with AES-256-GCM, done by the
  system's OpenSSL 3 as for `crypto/tls`.
- `compress/flate`, `compress/gzip` and `compress/zlib`: streaming readers and
  writers, and `Compress` and `Decompress` for data in memory. `Decompress`
  takes the largest size that the result may have.
- `crypto/hmac`, with a comparison whose time doesn't depend on the contents,
  and `crypto/sha512` (SHA-512 and SHA-384). The digests of `crypto/sha256`,
  `crypto/sha1` and `crypto/md5` got `Size` and `BlockSize` methods.
- `crypto/tls`, and https in `http` for clients and servers. Both load the
  system's OpenSSL 3 at their first use.
- `clone` methods that a type declares itself can be called from other packages.
- `alloyc` runs on arm64 Linux and on macOS, and builds programs for them.
- Pushing a `vX.Y.Z` tag builds `alloyc` and publishes a GitHub
  release with a Linux amd64 archive, checksums and notes from this file.
  `alloyc version` now names the release, or the exact commit, however it
  was installed, and building with a clang older than 18 says what to
  install.
- `http.Server.ContainPanics`, off by default: a panic in a handler answers 500
  and ends only that request, not the program. It leaks what the request held,
  and a `Mutex` it was changing can't be used again: see `docs/CONCURRENCY.md`.

### Changed

- An idle HTTP connection uses about 10 KiB again instead of 14, unless it has
  had a compressed response: the server's compressor is no longer part of every
  connection's stack.
- Two `extern func` declarations of one name with different signatures are an
  error. Before, one of them was silently used for both. Give both the signature
  of the C function.
- `hash/crc32` uses the processor's carry-less multiplication or CRC32
  instructions where there are any, which is about ten times as fast on x86-64.
- `http.Client` sends `Accept-Encoding: gzip` and decompresses such responses,
  within `MaxBodyBytes` of decompressed body. To get the body as the server
  sends it, and to have no gzip asked for, set the request's `Accept-Encoding`
  yourself, to `identity` for example. A response that says it is gzip and
  isn't, or is damaged, is now an Err; the body of a redirect that is followed
  is not looked at.
- On Linux, task and generator stacks ask for small pages
  (`MADV_NOHUGEPAGE`), so a blocked task on a kernel with multi-size THP
  enabled holds 4 KiB instead of 16 KiB. No change on macOS, and no
  measured slowdown.
- The language is at the top of the repository instead of in `lang/`. To
  update a clone, pull and run `go install ./cmd/alloyc` at its top. Without
  one, use `go install github.com/anicoll/alloy/cmd/alloyc@latest`.
- `http.Client` leaves out `Cookie` and `Proxy-Authorization`, as it did
  `Authorization`, once a redirect leaves the first host.

### Fixed

- `http.Server` no longer answers 400 to a request whose body is still arriving
  when the server is told to stop.
- On Linux, a program built with `--sanitize=thread` no longer misses signals it
  waits for with `signal.Notify`.
- With `http.Server.ContainPanics`, a panic after a 204 or 304 had been flushed
  no longer sends a second response head.

- `http.Server` sends nothing after the head of a 204 or 304 response whose
  handler calls `Flush`. It used to send an empty chunk, which a client could
  take for the start of the next response.
- Programs built with `--sanitize` start on macOS. Leaks aren't looked for
  there.

### Deprecated

- `crypto/sha1.New` and `crypto/sha1.Sum` are deprecated: SHA-1 is
  broken as a security measure. Use `crypto/sha256.New` and
  `crypto/sha256.Sum256` instead. The functions still work and warn at
  the call site; they will be removed after at least one minor release.

## [0.1.0] — draft 0

The first draft. A Go-like language with no garbage collector, compiled
ahead of time through LLVM, with a standard library, language server,
formatter and test runner.

- Programs are command-line programs in `.alloy` files, built with
  `alloyc build`, `run`, `check` and `test`.
- Nothing is stable yet: see `docs/STABILITY.md`. This is the first
  changelog entry; earlier work was committed directly to `main` as the
  draft was developed.

[Unreleased]: https://github.com/anicoll/alloy/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/anicoll/alloy/releases/tag/v0.1.0
