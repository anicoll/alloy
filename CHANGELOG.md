# Changelog

All notable changes to the Alloy language and `alloyc`. Breaking changes
come first in each release, each with how to update the code. See
[`docs/STABILITY.md`](docs/STABILITY.md) for what a version number
promises.

## [Unreleased]

### Added

- Packages from other git repositories, each at a fixed version: `alloy.mod`
  and `alloy.sum`, `alloyc get` and `alloyc mod init`, `download`, `tidy` and
  `verify`. See [`docs/PACKAGES.md`](docs/PACKAGES.md). Programs without an
  `alloy.mod` build as before. A dependency can't declare `extern func`.
- Error messages show control characters as `\x1b` instead of sending them to
  the terminal.
- `crypto/tls`, and https in `http` for clients and servers. Both load the
  system's OpenSSL 3 at their first use.
- `clone` methods that a type declares itself can be called from other packages.
- `alloyc` runs on arm64 Linux and on macOS, and builds programs for them.
- Pushing a `vX.Y.Z` tag builds `alloyc` and publishes a GitHub
  release with a Linux amd64 archive, checksums and notes from this file.
  `alloyc version` now names the release, or the exact commit, however it
  was installed, and building with a clang older than 18 says what to
  install.

### Changed

- Two `extern func` declarations of one name with different signatures are an
  error. Before, one of them was silently used for both. Give both the signature
  of the C function.
- On Linux, task and generator stacks ask for small pages
  (`MADV_NOHUGEPAGE`), so a blocked task on a kernel with multi-size THP
  enabled holds 4 KiB instead of 16 KiB. No change on macOS, and no
  measured slowdown.
- The language is at the top of the repository instead of in `lang/`. To
  update a clone, pull and run `go install ./cmd/alloyc` at its top. Without
  one, use `go install github.com/anicoll/alloy/cmd/alloyc@latest`.
- `http.Client` leaves out `Cookie` and `Proxy-Authorization`, as it did
  `Authorization`, once a redirect leaves the first host.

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
