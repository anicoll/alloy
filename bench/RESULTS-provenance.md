# Allocation provenance through reflection and runtime helpers (issue #77)

Tool: `golife provenance` (static destination trees; with `-profile` and `-retained`, the profile join), `pkg/ownership` (heap walk), `bench/provdecode` (profile and walk producer), `bench/eval-provenance.sh`. Go 1.27.5, linux/amd64. Profiles are exact (`MemProfileRate=1`), 2 000 decodes (1 500 to 5 000 for the dependency workloads, counts in the script). Raw output is in `bench/results/provenance/<workload>/`. Provenance analysis time is 0.4 to 0.8 s per workload including package loading, on one machine.

## 1. What each kind of evidence can say

| Evidence | Source | Says | Cannot say |
|---|---|---|---|
| static | destination type of the decode or reflect call | which fields could receive storage, and of what kind (`slice_backing`, `string_bytes`, `map_storage`, `pointer_target`, `dynamic`) | which allocation did |
| profile | exact allocation profile, leaf frame and entry frame | how many bytes a helper allocated under a decode site | who owns them afterwards |
| profile+heap_walk | `pkg/ownership` on the last decoded value | how much storage each field holds, so allocated minus retained is storage the result does not keep | which individual allocation was superseded |

Every row carries its evidence label. A profile row alone is only ever `caller_owned_candidate`; it becomes `caller_owned_field` and `dependency_temporary` only through a heap walk, and the split is proportional per sink, not per allocation. Helper names are matched against a table verified per Go minor version (1.18 to 1.27): a toolchain outside it, a non-release version string, or a name not in the table is reported unknown with the reason (`known helper name, but the toolchain ... is outside its verified versions`, `unfamiliar allocation helper`).

## 2. The JSON holdout shape (`post`: 50 comments, tags, nested author, metadata map)

Previously 98.2% of the profile's bytes were unmatched by `golife coverage` (13.5 of 13.8 MB). Now:

| Mechanism (helper) | Share | Sink |
|---|---:|---|
| slice growth (`reflect.growslice`) | 86.3% | slice backing |
| string bytes (`encoding/json/v2.makeString`) | 6.3% | string bytes |
| map storage (`reflect.mapassign_faststr0`, `reflect.makemap`) | 4.9% | map storage |
| application allocation (`main.decodePost`'s own) | 1.9% | the existing analyses own it |
| typed object (`reflect.unsafe_New`) | 0.5% | pointer target |
| unknown (unfamiliar helpers, `sync.Pool`, `jsontext` internals) | 1.9% | none |

97.9% of bytes are attributed to a verified helper; every row of the largest three joins to the `decodePost` site through the `encoding/json.Unmarshal` frame. With the heap walk (static, profile and walk agree):

| Sink | allocations/op | allocated B/op | retained B/op | superseded B/op | allocated/retained |
|---|---:|---:|---:|---:|---:|
| slice backing | 12.0 | 5 952 | 3 136 | 2 816 | 1.90x |
| map storage | 2.0 | 336 | 80 | 256 | 4.20x |
| pointer target | 2.0 | 32 | 0 | 32 | n/a |
| string bytes | 27.0 | 432 | 459 | 0 | 0.94x |

Ownership classes of the 13.79 MB: caller-owned field 7.30 MB (52.9%), dependency temporary 6.21 MB (45.0%), unknown 0.27 MB (1.9%), runtime internal 0.02 MB. Reflection growth allocates 12 backing arrays per decode for the four slice fields; the result keeps four. `ints` (one 500-element `[]int`) shows the doubling directly: 9.5 growth generations per decode, 8 184 bytes allocated for 4 096 retained, 2.0x.

Destination fields by retained storage (heap walk, per decode): `post.Comments` 3 040 B, `Comments[].Author` 320 B, `Metadata` 80 B, `Tags` 64 B, `Comments[].Text` 39 B, `Author.Tags` 32 B. The walk counts shared storage once; fields reaching the same backing array report the remainder as `shared_bytes`.

## 3. Other validation shapes

| Shape | Allocated | Caller-owned field | Dependency temporary | Note |
|---|---:|---:|---:|---|
| `post`, fresh value each decode | 13.79 MB | 7.30 MB | 6.21 MB | |
| `populated`, same value decoded into again | 1.02 MB | 0.87 MB | 0.13 MB | the slice keeps its backing array: 92.6% fewer bytes than fresh |
| `ints`, 500-element slice | 16.45 MB | 8.19 MB | 8.18 MB | growth doubles |
| `optional`, pointer fields, one null slice | 0.18 MB | 0.05 MB | 24 B | null leaves the slice sink at zero; 63% of the bytes are unknown (sync.Pool, `jsontext`) |

Static shapes (`testdata/provenance`, `golife provenance`): fresh and caller-provided destinations (`*Post` parameter), custom unmarshaler (`dynamic`, not looked into), interface-valued field (`dynamic`), `any` destination (unresolved with reason), unexported and `json:"-"` fields (omitted), `reflect.New(reflect.TypeOf(T{}))` (resolved) and `reflect.MakeSlice(t, ...)` with a `reflect.Type` parameter (unresolved).

## 4. Dependency-heavy workloads

| Workload | Bytes | Unmatched before (`golife coverage`) | Attributed to a verified helper now | Notes |
|---|---:|---:|---:|---|
| jsondecode | 13.5 MB | 98.8% | 98.5% | same shape as `post`; no heap walk, so candidates stay `caller_owned_candidate` |
| tmplrender | 121.3 MB | 100% | 45.9% | `reflect.unsafe_New` 22.8%, `reflect.MakeSlice` 7.6%, plus the `reflect.Value.call` and template frames below |
| pprofparse | 949.4 MB | 100% | 0% | allocations are `io.ReadAll`, `slices.Grow`, and the pprof decoder's own functions: not reflection helpers |
| cliparse | 93.3 MB | 91.3% | 0% | `flag`, `regexp` |
| httpreq | 1 106 MB | 39.2% | 0% | `bufio.NewReaderSize` 30%, `textproto.readMIMEHeader` 4%; 61% is the application's own `main.handle` |

The improvement is where the mechanism is a reflection or json helper: the JSON holdout and jsondecode (about 98%) and half of tmplrender. For the other three the unknown is explicit and named per function; none was forced into a class. `reflect.Value.call` (23% of tmplrender) and `text/template` frames stay unknown: they allocate call frames and results whose owner depends on the template's data flow.

## 5. Opportunity report (the JSON holdout shape)

| Strategy | Bytes (of 13.79 MB) | Evidence | Reachable by Alloy today |
|---|---:|---|---|
| Caller-provided destination reuse | 12.77 MB (92.6%), measured: `populated` allocates 1.02 MB | profile (both shapes) | yes in principle: a destination variable reused across loop iterations; needs the zero-vs-merge semantics of `Unmarshal` into a populated value to be safe (stale map entries and slice elements beyond the new length survive), so it needs a reset obligation, not a plain hoist |
| Dependency-local optimisation (presize growth) | 6.21 MB (45.0%) dependency temporary | profile+heap_walk | no: inside `reflect` and `encoding/json` |
| Backing-storage reuse of the result | 3 136 B/op retained slice storage | heap walk | covered by the caller-provided destination row |
| Temporary allocation elimination | 0.03 MB (`reflect.New` temporaries) | profile+heap_walk | no |
| Unknown ownership | 0.27 MB (1.9%) | profile | explicit |
| Unsupported semantics | custom unmarshalers, interface fields | static | declined |

Better attribution confers no transformation eligibility: nothing in this report rewrites a program.

## 6. Decision

The most valuable next strategy is **caller-provided destination reuse for decoders**, i.e. reusing the destination value across iterations with a type-aware reset, because 92.6% of the holdout's allocated bytes disappear when the destination keeps its slices (measured), against 45% as an upper bound for anything done to the decoder's growth steps, which Alloy cannot reach. Its prerequisite is exactly what #78 asks: the reset obligation for pointer-containing aggregates (maps and slices that survive a decode into a populated value).

## 7. Limits

- Slice, map and string attribution is by allocating helper and Go version; the table lists what was verified on Go 1.27.5 and rests on the helper names documented in the table's notes. Other minors in the 1.18 to 1.27 range were not run.
- Retained bytes come from a walk of the last decoded value only: a workload whose value size varies per operation is represented by one sample. Map storage is an estimate (entries times key and value size plus a word).
- The sink split is proportional (retained over allocated per sink); string bytes can show retained above allocated (6%) because the walk counts bytes the decoder aliases or interns.
- Static association never uses the profile: a site is joined to profile rows only through the decode entry frame and the application function containing the call; two decode calls in one function are reported `ambiguous`.
- Profiles are from `MemProfileRate=1` single-threaded runs; concurrency and per-request variation are not covered. Custom unmarshalers, reflection callbacks and `any` destinations remain unresolved unless analysed separately.
