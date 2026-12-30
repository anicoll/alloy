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

allow github.com/bob/tables files
```

One directive a line; `//` starts a comment.

- `module` is the path others import it by: host and path of the repository, and
  a directory in it if the module isn't at its top.
- `alloy` is the oldest compiler version that can build it. An older `alloyc`
  says so and stops.
- `require` is the lowest acceptable version of a direct dependency.
- `replace` builds a dependency from a directory instead, for working on both at
  once. The module still needs its `require` line, with any version, and it has
  no line in `alloy.sum`. `replace` only counts in the main module: the replace
  lines of dependencies are ignored.
- `allow` says what a dependency may use of the system: see
  [Permissions](#permissions). It too counts only in the main module.

The module of a program is the one of the nearest `alloy.mod` at or above the
directory of its `main` package. So an `alloy.mod` applies to everything below
its directory, also to a program that was meant to stand alone: a stray one in a
parent directory changes how its imports are read. A directory with its own
`alloy.mod` is not part of the module around it.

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

A dependency needs an `alloy.mod` whose `module` line is the path it is required
by. On `github.com` and `bitbucket.org` the repository is the first two parts of
the path after the host. On other hosts it is the shortest beginning of the path,
from a host and one part, that `git` can reach, trying at most 20; so GitLab's
subgroups work, as it has no project and group of one path. These tries never ask
for a password, so a private repository there needs a credential helper or SSH.
The rest of the path is the module's directory. The `/v2` of a major version is
not a directory: `.../v2` is found where version 1 was, and told apart by its
tags and its `module` line.

A dependency is ordinary Alloy code: `rawptr` and the rest of the low-level layer
stay limited to std, and it can't call C unless you [allow it](#calling-c). Its
`package main` directories can't be imported, and its tests aren't built.

## Versions

A version is a git tag `vMAJOR.MINOR.PATCH`, with an optional `-pre.release`. For
a module in a directory of a repository the tag is `DIR/vX.Y.Z`. A commit without
a tag is written `v0.0.0-YYYYMMDDhhmmss-abcdefabcdef`, from its UTC commit time and
the first twelve digits of its hash (`v2.0.0-...` for a `/v2` module). It is
lower than any release, so a release that another module requires wins over it.

Each module in the build is used in one version: the highest of the versions that
any `alloy.mod` in the build requires (minimal version selection, as in Go). A new
release upstream changes nothing until someone asks for it, so there is no lock
file besides the hashes.

From version 2 on, the major version is part of the module path
(`github.com/bob/tables/v2`), so that incompatible versions can be in one build.

## Permissions

A dependency can compute whatever it likes. To use the system it needs an
`allow` line in the main module's `alloy.mod`, one line for each module:

```
allow github.com/bob/tables files
allow github.com/eve/client net env   // reads HTTPS_PROXY
```

| Service | Lets a module |
|---|---|
| `files` | read, write, list and remove files; use any open descriptor by its number |
| `net` | connect, listen and look up names |
| `exec` | run other programs, and signal and wait for processes |
| `env` | read environment variables, the host name, and the home and temporary directories |
| `clock` | read the time, also from a timer's channel. Sleeping and `time.WithTimeout` need no permission |
| `random` | get random numbers from the system. A generator with a given seed needs no permission |
| `stdio` | print, log, and use standard input, output and error |
| `process` | end the program, read its arguments and process ID, find or change its directory, catch signals |

A build that needs more is refused, and so are `run`, `check` and `test`:

```
csv.alloy:12:1: error: the module github.com/bob/csv uses files and net, which alloy.mod doesn't allow it
    help: if you trust it with that, add to alloy.mod:  allow github.com/bob/csv files net
    files: csv.Load -> os.ReadFile
    net: csv.Load -> remote.Fetch -> http.Get
```

So when a new version starts to go online, the build says so. `alloyc get` shows
the same for the module it adds and for those that come with it, with the lines
to add. It never adds them itself.

- **All functions count,** called or not, of the packages that the program
  imports, directly or through others. A generic function counts once something
  uses it.
- **A module answers for the modules it calls.** If `csv` calls a function of
  `remote` that uses `net`, both need `net`. Otherwise `csv` could go online
  through a module that may.
- **What it is handed is not counted.** A module can read an `os.File`, write to
  a `net.Conn`, or call a function or a method of your own types that the program
  gave it. Whoever passes one on gives that access away. A value of std does count
  if the method called needs a permission by its documentation and the module
  imports its package: an `http.Client` can go to any address and an `exec.Cmd`
  runs a program, and the compiler can't tell who made it. That includes
  `testing.T`: a module with test helpers needs `stdio` for `t.Error`, and
  `process` for `t.Fatal`, `t.Skip` and `t.Lock`.
- **`net` includes a look at the clock,** as timeouts need one, and `stdio` the
  time in a log line.
- The documentation of each std function says what it needs: `Uses: files`.

### Calling C

A module can wrap a C library, such as SQLite. That is a decision of its own, and
none of the services above includes it:

```
allow-c github.com/bob/sqlite
```

**It gives up all the other promises for that module.** C can use files, the
network and other programs whatever the module's `allow` line says, and nothing
can tell you that it does. The compiler believes what an `extern func` says about
a C function, so a mistake in the module, or in the C library, can read or
overwrite any memory of your program, and crash it somewhere else. Add the line
only if you trust the module and the library with everything.

- A module needs it if one of its packages in the build declares an `extern func`,
  called or not, or imports `ffi`, or if its `alloy.mod` has a `link` line. The
  error and `alloyc get` list the functions and libraries.
- It is for that module alone. One that comes with it needs a line too, and a
  dependency's own `allow-c` lines count for nothing. A C function can only be
  called in the module that declares it, exported or not. A module that calls the
  Alloy functions of one that you allowed needs no line, so it can do through it
  what they offer.
- It allows nothing else: what the module's Alloy code uses of std still needs
  its `allow` line.
- Two `extern` declarations of one function, in any modules, must have one
  signature.

The library is one that is installed on the system. A module names it in its
`alloy.mod`, and so can the main module for its own C calls:

```
link sqlite3
```

It is a name and nothing more, as in `-lsqlite3`: no flag or path can be given, as
some would run code during the build. `LIBRARY_PATH` names directories to look in
besides the system's, such as `/opt/homebrew/lib` on macOS. No C source of a
module is compiled. The [`ffi`](std/ffi.md) package has what it takes to pass text and
addresses.

### What permissions don't do

They are checked when the program is compiled, and nothing holds the program back
when it runs. They are no sandbox:

- **`exec` is as good as everything,** as another program can do anything that you
  can.
- **`files` nearly is.** A module could change your shell's start-up files or the
  source of your program. On Linux it could write to `/proc/self/mem`, which is
  the memory of the program itself, past all the rules of the language.
- A module without permissions can still return wrong results, use up memory or
  never return, or panic, which ends the program.
- Any module can find out the local time zone, by formatting a time.
- A bug in the compiler or in std can be a way around them.

## Hashes

`alloy.sum` records the SHA-256 of the contents of each module version used, and
of its `alloy.mod`. `alloyc get` and `alloyc mod download` write it; commit it next
to `alloy.mod`. A download that doesn't match is refused, and so is a build that
uses a module with no line in it, or whose downloaded copy no longer matches:
every build hashes the modules it uses.

The hash is over a list of the module's files sorted by name, one line each: the
SHA-256 of the contents, two spaces and the name. Only names and contents count.

## Commands

| | |
|---|---|
| `alloyc mod init PATH` | write an `alloy.mod` here |
| `alloyc get PATH[@VERSION]` | require a module: its latest release, or a tag, branch or commit. PATH can also be that of a package in the module. Says what it uses and `alloy.mod` doesn't allow yet |
| `alloyc mod download` | fetch everything the build needs |
| `alloyc mod tidy` | drop requirements that nothing imports, except those whose removal would lower the version of another module. One that nothing imports and can't be fetched any more is dropped too, but where that could lower a version, tidy stops with an error and changes nothing. `allow` and `allow-c` lines of modules that aren't in the build are dropped |
| `alloyc mod verify` | check the downloaded modules against `alloy.sum` |

`alloyc doc PATH` documents a package of the module or of one it requires, by its
import path.

Before you release a library, run `alloyc check` in each of its packages: it
reports errors about moves and borrows also in functions that nothing calls,
except in some generic ones ([TOUR.md](TOUR.md#tools)). It doesn't do so for the
modules you require: check those in their own directory. Then
`alloyc doc -lends -against FILE PATH` shows whether the functions of a package
borrow something else than before ([STABILITY.md](STABILITY.md#what-a-function-borrows)).

`alloyc doc -uses PATH` lists what each public function was found to use of the
system, and `-against FILE` shows how that differs from an earlier listing. "More
may be used" marks what it can't tell. For a generic function, what a caller's
own `String`, `drop`, `clone`, `==` or hash does is not counted.

## The shared cache

Modules are kept in `$ALLOY_MODCACHE`, or else in `alloy/mod` in the user's cache
directory, read-only. All projects share it: a version is there once, however
many of them use it. So a version
that one project has fetched can be used by the others when its repository can't
be reached or was deleted, with `alloyc get PATH@v1.2.3` as with
`alloyc mod download`. Name the version in full: which one is the latest, and
what a branch stands for, only the repository can tell. PATH should be that of
the module: for a package in it the repository is asked first, as there may be a
module of its own at that path.

A machine whose cache doesn't have the version can't build without the
repository. Keep a copy of the cache directory if you depend on one that may go
away; `alloy.sum` says whether a copy is what you used before.

`build`, `run`, `check`, `test`, `doc` and `lsp` never use the network. If a module isn't
there yet they say which command fetches it.

Downloads use the `git` command, so private repositories work with its usual
credentials. Without a terminal, as on a build machine, `git` never asks on one,
and still runs the `GIT_ASKPASS` or `core.askPass` program that you set. Nothing from a dependency is ever run while
downloading or building: git hooks are off, submodules aren't fetched, and there
are no build scripts. A mirror you point at can also hold a version for a
machine whose cache is empty; see [Mirrors](#mirrors).

A module's files are those of the commit's tree, byte for byte: nothing is
checked out, so `.gitattributes`, filters and Git LFS change nothing. A module is
refused if it holds a symbolic link, more than 10000 files or 64 MiB, or a file
name that some system can't hold: one that isn't printable ASCII (some systems
take two spellings of other letters for one name), has one of `\ : < > " | ? *`,
ends in a dot or a space, is a Windows device name such as `CON` or `COM1.txt`,
or differs from another only in case.

Only `https` and `ssh` are spoken. Only the commit that is wanted is fetched,
where the server allows it, and else the history. All the fetching of one command
is stopped after 10 minutes, when it has written 1 GiB, or when a transfer stays
under 1000 bytes a second for a minute.

The downloaded copies are read-only; `chmod -R u+w` makes them removable.

## Mirrors

`ALLOY_MIRROR` names a mirror: a base URL, such as
`https://mirrors.example.com/alloy`. With it unset, fetching is as it was.
With it set, `alloyc mod download`, `alloyc get` and `alloyc mod tidy` ask
the mirror first for an exact version, then the repository. Only an exact
version can be asked of it: which one is the latest, and what a branch or a
tag name stands for, only the repository can tell.

It must be an https URL without a user name, password or query; http is only
for a mirror on this machine. Anything else is an error for each of these
commands, also when there is nothing to fetch. A redirect is followed only to https. If the mirror
doesn't answer, sends less than 30000 bytes in 30 seconds, or answers with
something other than the module or "not found", `alloyc` says so and asks the
repository. A mirror that didn't answer isn't asked again by the same command, and
neither is one that has taken 5 minutes in all.

To fill a mirror, zip each cache directory `<path>@<version>` into a file
`<path>@<version>.zip` at the same path, with capitals written `!x` as in the
cache, and serve the tree over https with any static file server. One zip
per module version is all it takes, so the mirror is nothing but files.

`alloy.sum` still refuses contents that differ from what it records, wherever
they came from. Whoever adds a module for the first time trusts the mirror
instead of the repository, so point `ALLOY_MIRROR` only at a mirror you run
or whose contents you check. A mirror's files get the same limits as a
repository download, and `build`, `run`, `check`, `test`, `doc` and `lsp`
still never use the network.

A public default mirror, as Go has, is not built: it would cost hosting, and
abuse, takedown and licence questions would come with it, and it would learn
which modules people use. The layout above is one such a mirror could reuse
later.
