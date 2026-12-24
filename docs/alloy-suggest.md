# alloy suggest/explain: allocation-cost-ranked optimisation advice (#132)

`alloy suggest` tells a developer which allocation sites cost the most
and why Alloy can or cannot optimise each one. `alloy explain` drills
into a single site. Both are **read-only**: they run the same
single-load static analysis as `analyse`/`diff` and never edit source,
never apply a rewrite, and never let a profile grant eligibility or
discharge an ownership obligation. Automatic profile-directed rewrites
would need a separate decision and are not implemented here.

Builds on the existing coverage attribution (`internal/coverage`),
the canonical allocation identity from #118 (`internal/allocid`, via
the shared analysis context), and the analyser classifications.

## Reproducible example (development workload)

`bench/reusebuf` is a public development workload (the frozen #119
holdout corpus is not used or touched). Its stock binary can write an
exact (rate-1) heap profile with `-memprofile`:

```sh
# 1. Build the stock workload and capture a heap profile.
go build -o /tmp/reusebuf-stock ./bench/reusebuf
/tmp/reusebuf-stock -mode=stock -ops=20000 -memprofile=/tmp/reusebuf.prof

# 2. Rank suggestions by observed allocation bytes.
go run ./cmd/alloy suggest -profile=/tmp/reusebuf.prof ./bench/reusebuf

# 3. Static-only report (no profile): eligible sites first, then the rest.
go run ./cmd/alloy suggest ./bench/reusebuf

# 4. Machine-readable, versioned JSON (schema_version 1).
go run ./cmd/alloy suggest -format=json -profile=/tmp/reusebuf.prof ./bench/reusebuf

# 5. Explain one site by its exact ID from the suggest output...
go run ./cmd/alloy explain -profile=/tmp/reusebuf.prof \
  -site='<site_id from step 2>' ./bench/reusebuf
# ...or with the selector as the last argument after the patterns.
go run ./cmd/alloy explain -profile=/tmp/reusebuf.prof \
  ./bench/reusebuf '<site_id from step 2>'
```

Observed output for step 2 on go1.27.5 (linux/amd64), trimmed to the
head (`-top=2`); counts are for `-ops=20000` at `MemProfileRate=1`:

```text
profile      /tmp/reusebuf.prof (85 samples) types=alloc_objects(count),alloc_space(bytes),inuse_objects(count),inuse_space(bytes) period=space/bytes 1 confidence=verified
             mapping /tmp/reusebuf-stock build_id=d00ed8d400a510ab197fee5f…

totals (profile cost is kept whole; nothing is dropped)
  profile total       1280241 objects, 5604967936 bytes
  attributed          1280053 objects, 5604936816 bytes
  eligible            1280001 objects, 5604606704 bytes (attributed and eligible without assumptions)
  eligible conditional 0 objects, 0 bytes (attributed, assumptions required)
  ambiguous           0 objects, 0 bytes (counted for no site)
  unmatched           188 objects, 31120 bytes (see unmatched groups below)
  measured savings    0 objects, 0 bytes (not measured here; see notes)

#1 github.com/anicoll/alloy/bench/reusebuf.process#alloc1@…/bench/reusebuf/main.go:30:17
  cost        1280001 objects, 5604606704 bytes attribution=exact
  eligibility eligible: plan-engine reuse transform proposes this site (see preview)
```

Each suggestion carries: exact site ID and source position, observed
cost and attribution state, eligibility with its reason, the
retention/alias path and retention root where known, outstanding
obligations (with statuses), trusted assumptions, decline reasons, and
— when the existing plan-engine rewrite applies — the proposed preview
(full diff via `explain`/`diff`). `profile_line` is present when a profile shows
the cost at another line than the position: the slice behind variadic arguments
is profiled at the line of the call's opening parenthesis. Unmatched cost (runtime, compiler
generated, dependencies, unanalysed packages) is grouped under
`unmatched` in JSON and listed in text; it stays in the profile total.

## Flags

Alloy flags come first, then package patterns. Strategy and trust
flags (`-typed`, `-trust-io-contract`, …) mean what they mean for
`analyse`: they change the static eligibility/preview, never the
profile join.

| Flag | Meaning |
|---|---|
| `-profile=mem.prof` | Go pprof heap profile with `alloc_space` and `alloc_objects` sample types. Omit for the static-only report. |
| `-rank=bytes\|objects\|static` | Ranking key. Default: `bytes` with a profile, `static` without. `-rank=bytes/objects` without `-profile` is an error. |
| `-top=N` | suggest only: keep the top N suggestions (`0` = all). Totals and unmatched totals are unaffected. |
| `-site=<id>` | explain only: exact site ID or exact `file:line:col` position. A column-less `file:line` also matches a site whose `profile_line` it names; one matching several sites is ambiguous and refused, naming the exact IDs. |
| `-format=json\|text` | Output (default text). JSON is versioned (`schema_version: 1`). |

`-optimise` is rejected for both commands. `-profile/-rank/-site/-top`
are rejected by `analyse`/`diff`/`build`/`test` rather than dropped.

## Profiles: provenance, staleness, confidence

A profile contributes cost weights only. The report records its
sample types and units, default sample type, period type/value
(the sampling period, e.g. `MemProfileRate`), sample count, and the
first mapping's filename and build ID.

`profile_confidence` states how far that evidence can be trusted:

- `verified` — the mapping binary still exists at its recorded path
  and its Go version matches the analysed build. **Keep the profiled
  binary at the recorded path** (as in the example above) or
  provenance cannot be verified.
- `unverifiable` — no mapping filename/build ID, or the mapping binary
  is gone/unreadable. Attribution is shown, but not presented as
  verified against this build.
- `low` — evidence actively distrusted: a `stale_profile` warning (an
  analysed source file changed after the profile was written), a
  `profile_build_mismatch` warning (mapping binary built with a
  different Go version), or an `empty_profile` (no samples/zero totals).
- `not_supplied` — static-only report.

Other warnings never change a safety decision: `ambiguous_sites`
(samples whose function/file/line matches several heap sites — their
cost is counted as ambiguous for no site), `inlined_frames` (inline
chains are reported per site, not hidden), `unmatched_present`, and
`resolver_unavailable` (module resolution failed; dependency packages
are then classified by path shape only).

Attribution joins exactly as `internal/coverage` does: normalised
function + file base name + line, heap sites only. That line-level
join is why same-line sites are ambiguous rather than guessed, and why
`allocid`'s column-level site identity is reported but cannot be
recovered from a pprof sample.

Exit status: `0` success; `1` analysis/profile failure; `2` usage or
selector errors (missing/unknown/ambiguous `-site`, unsupported flag
combinations).

## Metric definitions (coordinated with #119)

These definitions intentionally match the coverage pipeline's
vocabulary so suggest numbers and coverage numbers can be compared:

| Term | Definition |
|---|---|
| Profile total | Sum of `alloc_space`/`alloc_objects` over **all** samples, including dependency, runtime, ambiguous and unmatched cost. The denominator never shrinks. |
| Attributed | Cost that joined exactly one heap site (coverage join semantics). |
| Implicit | Cost that joined exactly one implicit operation (closure, boxing, append growth and others, #147). Listed under `implicit`, never eligible. Profile total = attributed + implicit + ambiguous + unmatched. |
| Eligible | Attributed cost at sites eligible **without** trusted assumptions (plan-engine reuse proposed, or plan eligible unconditionally). |
| Eligible conditional | Attributed cost at sites eligible only under listed trusted assumptions. Reported apart, never merged into eligible. |
| Ambiguous / unmatched | Profile cost joining several sites, or no analysed site. Kept visible in totals and (for unmatched) as per-location groups classified runtime / compiler-generated / stdlib / dependency / application-unmatched / unresolved. |
| Measured savings | **Always zero in suggest.** A baseline allocation profile measures exposure, not savings. #119's A/B protocol (eliminated bytes, A/A empty-overlay control, intervals) owns savings measurement; reuse also retains storage, so eligible bytes are not bytes saved. |

Ranking by `bytes` or `objects` only reorders suggestions; it cannot
change any eligibility, obligation or decline. The test suite pins
this by flipping profile weights and asserting identical safety
decisions. Small cost differences must not be over-read: the overlay
build-layout artefact (~10%, PERF-008/#119) applies to performance
comparisons, and sampled profiles (`MemProfileRate > 1`) scale
estimates rather than count exact allocations.

## Limitations

- A method that no static call reaches is reported but never eligible, because
  `diff` and `build` do not rewrite it.
- Static-only reports carry no observed cost: ordering is
  eligible → conditional → declined, then position. Treat it as a
  checklist, not a ranking by cost.
- Line-level profile joins cannot separate same-line sites; their
  combined cost shows as ambiguous.
- Implicit operations the compiler keeps off the heap take no cost.
  Their escape status is `heap` or `unverified` otherwise; see
  `docs/research/implicit-allocations-147/` for what is inventoried.
- Dependency and stdlib allocations are shown as unmatched groups
  with no eligibility claim — Alloy optimises only analysed sites.
- Provenance `verified` needs the profiled binary on disk at the
  recorded mapping path; stale detection uses source mtimes, which
  is a heuristic (content hashes would be stronger).
- Nothing here is a savings claim, a reclamation authorisation, or a
  new optimisation rule. See `LIMITATIONS.md` and
  `docs/audit/decision.md`.
