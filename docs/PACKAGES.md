# Packages from other repositories

A project can use packages that live in other git repositories, each at a fixed
version. There is no central registry, and a program without a project file
builds as before.

## The project file

`alloy.mod`, at the top of a repository, names the module and what it needs:

```
module github.com/ann/report

alloy 0.1

require github.com/bob/tables v1.4.0
require github.com/eve/colour v0.3.1

replace github.com/bob/tables => ../tables
```

One directive a line; `//` starts a comment.

- `module` is the path others import it by: host and path of the repository, and
  a directory in it if the module isn't at its top.
- `alloy` is the oldest compiler version that can build it. An older `alloyc`
  says so and stops.
- `require` is the lowest acceptable version of a direct dependency.
- `replace` builds a dependency from a directory instead, for working on both at
  once. It only counts in the main module: the replace lines of dependencies are
  ignored.

## Imports

```go
import "github.com/bob/tables"            // the package at the top of that module
import "github.com/bob/tables/csv"        // a directory in it
import "./geometry"                       // relative, as before
import "strings"                          // std, as before
```

A path whose first part contains a dot is a package of a module; std paths never
have one. The module is the one with the longest path that is a prefix of the
import. A module's own packages can be imported by their full path as well as by a
relative one: both are the same package. A relative import can't leave its
module. A program imports only modules its own `alloy.mod` requires, and a
dependency only what its own requires, so nothing works by accident.

A dependency is ordinary Alloy code: `rawptr` and the rest of the low-level layer
stay limited to std. Its `package main` directories can't be imported, and its
tests aren't built.

## Versions

A version is a git tag `vMAJOR.MINOR.PATCH`, with an optional `-pre.release`. For
a module in a directory of a repository the tag is `DIR/vX.Y.Z`. A commit without
a tag is written `v0.0.0-YYYYMMDDhhmmss-abcdefabcdef`, from its UTC commit time and
the first twelve digits of its hash.

Each module in the build is used in one version: the highest of the versions that
any `alloy.mod` in the build requires (minimal version selection, as in Go). A new
release upstream changes nothing until someone asks for it, so there is no lock
file besides the hashes.

From version 2 on, the major version is part of the module path
(`github.com/bob/tables/v2`), so that incompatible versions can be in one build.

## Hashes

`alloy.sum` records the SHA-256 of the contents of each module version used, and
of its `alloy.mod`. `alloyc get` and `alloyc mod download` write it; commit it next
to `alloy.mod`. A download that doesn't match is refused, and so is a build that
uses a module with no line in it.

## Commands

| | |
|---|---|
| `alloyc mod init PATH` | write an `alloy.mod` here |
| `alloyc get PATH[@VERSION]` | require a module: its latest release, or a tag, branch or commit |
| `alloyc mod download` | fetch everything the build needs |
| `alloyc mod tidy` | drop requirements that nothing imports |
| `alloyc mod verify` | check the downloaded modules against `alloy.sum` |

`build`, `run`, `check`, `test` and `lsp` never use the network. If a module isn't
there yet they say which command fetches it.

Downloads use the `git` command, so private repositories work with its usual
credentials. Modules are kept in `$ALLOY_MODCACHE`, or else in `alloy/mod` in the
user's cache directory, read-only. Nothing from a dependency is ever run while
downloading or building: git hooks are off, submodules aren't fetched, and there
are no build scripts. Symbolic links in a module are refused.
