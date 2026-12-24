# alloy CLI: preview and opt-in optimised build/test with stock Go (#131)

`cmd/alloy` packages the existing, audit-restricted `golife reuse`
optimisations for use on an ordinary Go module with the stock toolchain.
`cmd/golife` remains the research analyser; nothing here adds eligibility
rules, a legacy engine, runtime changes or physical frees, and the garbage
collector stays responsible for all memory.

The supported subset is the one in [`LIMITATIONS.md`](../LIMITATIONS.md) §9:
plan-engine byte-buffer reuse, plus opt-in `-typed`, `-growth` and `-regions`.
[`docs/audit/decision.md`](audit/decision.md) §4 also lists `-slots`, which has
changed since: `-slots` is accepted but **switched off**. It declines every site as `strategy_disabled`, because it kept
changing what programs do ([`docs/research/171`](research/171/results.md)).
Trusted assumptions (`-trust-io-contract`, `-trust-decoders`) are off by
default, are never defaults, and every site relying on one is reported as
**conditional** with the assumption named.

## First run (reproducible)

From the root of a Go module (the examples use this repository's
`bench/reusebuf`; substitute your own package pattern):

```sh
# 1. Preview only. Never edits the working tree.
go run ./cmd/alloy analyse ./bench/reusebuf
go run ./cmd/alloy analyse -format=json ./bench/reusebuf   # machine-readable
go run ./cmd/alloy diff ./bench/reusebuf                   # diffs only

# 2. Build with the rewrites applied through a temporary -overlay.
go run ./cmd/alloy build -optimise -o /tmp/reusebuf-alloy ./bench/reusebuf
/tmp/reusebuf-alloy            # stock flags/behaviour of the program itself

# 3. Test the rewritten program the same way.
go run ./cmd/alloy test -optimise ./bench/reusebuf
```

`analyse` prints, per site: the exact site ID (the reclamation plan's
allocation ID, which embeds `file:line:col`), its proposed or declined
state, the decline reason verbatim from the plan engine, any trusted
assumption, and the analyser's own verdict for comparison. Proposed files
are shown as unified diffs. Declined sites are left exactly as stock Go
leaves them.

If no site is eligible, `build -optimise` reports
`0 eligible sites … stock go build, no overlay` and runs the stock build.

## Commands and flags

Alloy flags come first, then an optional `--`, then the go tool's
arguments. Arguments are passed to `go build`/`go test` as an argv slice —
never through a shell.

| Flag | Meaning |
|---|---|
| `-optimise` | build/test only: explicitly opt in to applying eligible rewrites. Without it, `alloy build`/`test` are stock passthroughs and no analysis runs. |
| `-tags=a,b` | build tags, used identically for analysis and the go tool. A different `-tags` later in the go arguments is a fingerprint mismatch (refused). |
| `-dir=d` | module directory to analyse/build in (default: working directory). |
| `-slots` | switched off (#171). Accepted; every slot site is reported as declined with `strategy_disabled`, a line on stderr and the `slots` field of the JSON report say so, and nothing else in the run changes. `ALLOY_UNSAFE_SLOTS=1` turns the rewrite on for verification only; the report then says that it is unsafe. |
| `-typed`, `-growth`, `-regions` | enable those plan-engine strategies (off by default; byte-buffer reuse is the base strategy when `-optimise` is given). |
| `-trust-io-contract` | accept `io_no_retain` conditional plans at the eligibility stage (assumption, off by default). The whole-loop re-entry proof still runs afterwards, so a loop whose io call is an interface method (dynamic call) or a non-leaf stdlib function (e.g. `io.ReadFull`) can still decline as `retained_across_unproven_call`; conditional transforms occur where both proofs pass (e.g. a concrete `*bytes.Buffer` writer). This matches `golife reuse` and is fail-closed (independent-test defect D1, #120). |
| `-trust-decoders` | accept `decoder_no_retain` conditional plans (assumption, off by default). |
| `-max-retain=N` | largest retained buffer length served from reused storage (default 1 MiB). |
| `-format=json\|text` | analyse/diff/suggest/explain output (default text). |
| `-profile=p` | suggest/explain only (#132): pprof heap profile with `alloc_space`/`alloc_objects`. Omit for a static-only suggest report. |
| `-rank=bytes\|objects\|static` | suggest/explain only: ranking key (default bytes with a profile, static without). |
| `-top=N` | suggest only: keep the top N suggestions (0 = all). |
| `-site=<id>` | explain only: exact site ID or `file:line:col` to explain; ambiguous selectors fail closed. |

`suggest` ranks heap sites by observed allocation cost (or statically)
with eligibility, obligations, retention paths and rewrite previews;
`explain` details one site. Both are read-only and a profile never
grants eligibility. See [`docs/alloy-suggest.md`](alloy-suggest.md)
for the reproducible example, provenance/confidence rules and metric
definitions coordinated with #119. The four flags above are rejected
by `analyse`/`diff`/`build`/`test`.

`reuse-check` reports memory that is used after it went back to a `sync.Pool`
or was truncated for reuse. It takes only `-format`, `-tags`, `-dir` and
`-possible`. See [`docs/alloy-reuse-check.md`](alloy-reuse-check.md).

### Supported go build/test flags

Validated before anything runs; anything else is rejected with the flag
named. Values may use `-flag=value` or `-flag value`.

- **Both, also with `-optimise`:** `-tags`, `-mod`, `-v`, `-x`, `-n`,
  `-trimpath`, `-a`, `-p`, `-buildvcs`.
- **`go build`, also with `-optimise`:** `-o`.
- **`go test`, also with `-optimise`:** `-run`, `-bench`, `-benchtime`,
  `-count`, `-timeout`, `-cpu`, `-short`, `-failfast`, and `-args …`
  (terminal: everything after it is test-binary arguments, passed through
  unvalidated).
- **Stock passthrough only** (rejected with `-optimise`, because they sit
  outside the analysis fingerprint): `-race`, `-cover`, `-covermode`,
  `-coverprofile`, `-exec`, `-ldflags`, `-gcflags`.

Never supported: `-overlay` in any form — alloy manages its own temporary
overlay in optimised mode and takes no overlay in stock mode (for a manual
overlay use `golife reuse -out`); `-modfile` (changes module resolution
away from the analysed module); and every other flag not listed above
(e.g. `-buildmode`, `-toolexec`, `-compiler`). `GOFLAGS` is checked the
same way: an `-overlay`, a `-modfile`, or a conflicting `-tags` there is
refused.

## Fingerprint matching

An optimised build runs only when the analysed program and the actual
`go build`/`go test` invocation have the same build identity, derived
independently on each side:

- toolchain (`go version` of the go tool vs. the toolchain alloy was built
  with),
- target (`GOOS`/`GOARCH` from `go env` under the invocation environment),
- build tags (alloy `-tags` and any go-argument `-tags` must agree),
- package patterns,
- module resolution (`go list -m all` module@version set, run on each side).

Any mismatch is reported field by field, exits non-zero, and **never**
falls back to a stock build. The same no-fallback rule applies when the
optimised build/test itself fails: its exit status is propagated verbatim.
(`golife reuse` on its own compile-checks its overlay and exits 1 on
failure, B10 of #121.)

## Temporary files, concurrency, cancellation

Each optimised invocation creates one private directory
(`os.MkdirTemp("", "alloy-*")`) holding the rewritten files and
`overlay.json`, and removes it on every exit path — success, build/test
failure, error, and signal cancellation (the go tool runs under a
signal-aware context, so Ctrl-C/SIGTERM reaches it and the directory is
still cleaned up). Concurrent invocations therefore never share overlay
state. The working tree and the module cache are never written by
`analyse`/`diff`; builds write only where the go tool itself writes
(build cache, `-o` target requested by the user).

## Exit status

- `0` — success (including "0 eligible sites; stock build").
- `1` — analysis failure, go tool could not start, or the go tool's own
  failure status propagated (build/test failures keep their code).
- `2` — usage/configuration error: unknown or unsupported flags, a
  user `-overlay`/`-modfile`, GOFLAGS conflicts, fingerprint mismatch,
  or a missing/unknown/ambiguous `explain -site` selector.

Build/test failures of an optimised run are reported as
`optimised go … failed …; not retrying as a stock …`.

## CI example

```yaml
- name: Alloy preview (must not dirty the tree)
  run: |
    go run ./cmd/alloy analyse ./...
    test -z "$(git status --porcelain)"

- name: Optimised build and test
  run: |
    go run ./cmd/alloy build -optimise -o /tmp/app ./cmd/myapp
    go run ./cmd/alloy test -optimise ./...
```

This repository's own CI runs the same shape against `bench/reusebuf`
(see `.github/workflows/ci.yml`).

## Coordination notes

- **#118 (shared analysis context):** alloy loads the program once and
  builds reclamation plans once per invocation (`load.Load` +
  `reclaim.Build`), then feeds them to the existing plan-engine transform.
  When #118 lands its shared context, alloy should consume it instead of
  building plans directly; no CLI behaviour depends on the difference.
- **#119 (holdouts):** no holdout workload is touched or measured here;
  `bench/` holdouts keep their frozen status.
- **#120 (independent verification):** the wrapper's test suite
  (`cmd/alloy/alloy_test.go`) covers an eligible buffer, a surviving
  alias, no-op builds, mismatched tags, a fake-toolchain fingerprint
  mismatch, failing tests, malformed/conflicting overlays, concurrent
  invocations, temp cleanup, and source/module-cache immutability. #120 is
  asked to test the wrapper independently; this issue does not close that
  hand-off.
- **#121 (B10):** see "no fallback" above.

## Limitations

Everything in `LIMITATIONS.md` §9 and the audit decision applies: reuse is
not reclamation, nothing is freed, release-point reports do not authorise
reclamation, and a clean optimised test run is one observed execution, not
a proof. The overlay artefact (~10% build-layout noise, PERF-008/#119)
means small performance differences must not be attributed to the rewrite.
