# Holdout v2 result (#119)

**0 of 4 workloads pass.** `golife reuse` rewrote nothing in any of them, so the generated binaries are byte for byte the stock binaries. Under the rule fixed in [`PROTOCOL.md`](../../../bench/holdout-v2/PROTOCOL.md), fewer than 2 passes means **Reconsider**.

**The runner withheld its own verdict.** `runner analyse` reports `"verdict": "none"` with the problem `sessions ran on different machines`. The next section says why, and why the result is recorded anyway.

- Pinned Alloy and runner revision: `5bd658e52d23eb384b3ebfbd7f631ab41df1ba18`
- Two sessions on 2026-12-24, 20 valid blocks per workload in each
- No threshold, workload, dataset, flag or target was changed, and no session was repeated

## The runner's objection

The runner treats two sessions as the same machine only if the CPU model and `MemTotal` are both equal. `MemTotal` differs by 8 kB:

| | Session 1 | Session 2 |
|---|---|---|
| Started (UTC) | 06:32 | 09:28 |
| CPU model | redacted | the same model |
| `MemTotal` | redacted | 8 kB less |
| Kernel | redacted | a later package of the same release |
| Boot id | redacted | different |

The kernel package was updated between the sessions. `MemTotal` is what the kernel leaves available after its own reservations, so the update is the likely cause of the 8 kB. That is an inference: the files hold no hardware serial number that would prove it is one machine. The owner ran both sessions on their own machine.

The protocol asks for the same machine and a reboot. It does not mention `MemTotal` or the kernel version. The runner was not changed to make the check pass.

The objection cannot hide a pass. A pass needs a gain in both sessions, neither session shows one for any workload, and E is the same binary as A in each session.

## Gate

E/A' is the generated build against the stock build with an empty overlay. Each cell gives session 1, then session 2.

| Workload | CPU/op, 95% upper bound (limit 0.90) | Peak RSS, 95% upper bound (limit 0.80) | p99 estimate (limit 1.05) | Passes |
|---|---|---|---|---|
| `dns` | 1.0005, 1.0032 | 1.0093, 1.0072 | 0.9994, 1.0023 | no |
| `logging` | 0.9999, 1.0038 | 1.0013, 0.9987 | 1.0051, 1.0039 | no |
| `markdown` | 1.0009, 1.0029 | 1.0050, 1.0099 | 0.9980, 0.9973 | no |
| `protobuf` | 1.0048, 1.0035 | 0.9960, 0.9971 | 1.0009, 0.9941 | no |

Correctness: every run's checksum equals the manifest's `expected_checksum`. The runner ran each workload's tests under stock and under E in both sessions and recorded no failure. No upstream package was rewritten, so there were no upstream tests to compare.

## What `golife reuse` declined

The tool considered 22 sites and declined all of them, identically in both sessions. No file was rewritten.

| Workload | Site | Function | Reason |
|---|---|---|---|
| `dns` | `dnssec.go:675:3` | `rawSignatureData` | plan declines: unknown_call_effect/callee_retains (callee github.com/miekg/dns.PackRR may retain parameter 1) |
| `dns` | `dnssec.go:675:15` | `rawSignatureData` | plan declines: unknown_call_effect/callee_retains (callee github.com/miekg/dns.PackRR may retain parameter 1) |
| `dns` | `msg.go:843:3` | `unpack` | no reclamation plan covers this allocation |
| `dns` | `xfr.go:225:3` | `Out` | no reclamation plan covers this allocation |
| `dns` | `dns/work.go:55:4` | `load` | strategy_disabled: slot reuse is switched off, see docs/research/171 |
| `dns` | `dns/work.go:49:3` | `load` | plan declines: unknown_call_effect/callee_retains (callee (*github.com/miekg/dns.Msg).Unpack may retain parameter 0) |
| `logging` | `logging/work.go:62:3` | `load` | plan is conditional on assumption decoder_no_retain, which is not accepted |
| `markdown` | `util/unicode_case_folding.go:14:3` | `init` | strategy_disabled: slot reuse is switched off, see docs/research/171 |
| `markdown` | `util/util.go:990:2` | `Add` | strategy_disabled: slot reuse is switched off, see docs/research/171 |
| `markdown` | `util/util.go:998:3` | `Extend` | no reclamation plan covers this allocation |
| `markdown` | `util/util.go:1013:3` | `ExtendString` | no reclamation plan covers this allocation |
| `markdown` | `renderer/html/html.go:742:7` | `RenderAttributes` | reassigned |
| `protobuf` | `internal/descfmt/stringer.go:85:4` | `formatListOpt` | plan declines: unknown_call_effect/callee_retains (callee (*google.golang.org/protobuf/internal/descfmt.records).Append may retain parameter 0) |
| `protobuf` | `internal/impl/codec_extension.go:150:4` | `lazyInit` | plan declines: unsupported_transformation/no_backend (region reuse is reported only; no backend exists) |
| `protobuf` | `internal/impl/codec_message.go:96:3` | `makeCoderMethods` | no reclamation plan covers this allocation |
| `protobuf` | `internal/impl/codec_message_opaque.go:45:3` | `makeOpaqueCoderMethods` | no reclamation plan covers this allocation |
| `protobuf` | `internal/impl/codec_message_opaque.go:61:3` | `makeOpaqueCoderMethods` | plan declines: unresolved_backing_storage/alias_stored (an alias is stored into memory that may outlive the iteration) |
| `protobuf` | `internal/impl/equal.go:94:4` | `equalMessage` | plan declines: unknown_call_effect/callee_retains (callee (*google.golang.org/protobuf/internal/impl.ExtensionField).Value may retain parameter 0) |
| `protobuf` | `internal/impl/merge.go:94:4` | `mergePointer` | no reclamation plan covers this allocation |
| `protobuf` | `internal/impl/message_opaque.go:56:3` | `opaqueInitHook` | plan declines: unresolved_backing_storage/unmodelled_use (alias used by an unmodelled instruction (*ssa.MapUpdate)) |
| `protobuf` | `internal/impl/message_reflect.go:65:3` | `makeKnownFieldsFunc` | plan declines: unresolved_backing_storage/unmodelled_use (alias used by an unmodelled instruction (*ssa.MapUpdate)) |
| `protobuf` | `internal/impl/validate.go:303:4` | `validate` | function contains goto |

**Slot reuse was off.** The frozen flag set includes `-slots`, but #171 switched that strategy off before the pin, so three sites were declined as `strategy_disabled`. All three are set-up code: `load` in `dns` runs before timing starts, and the two in goldmark run in a package `init` and while a byte filter is built.

## What this does and does not show

CPU/op against stock, session 1 then session 2:

| Workload | Alloy (E/A') | Hand-written reuse (C/A) | `GOGC=200` (B/A) | `GOGC=200`, peak RSS |
|---|---|---|---|---|
| `dns` | 0.9990, 1.0018 | 0.8748, 0.8746 | 0.8763, 0.8761 | 1.3924, 1.3947 |
| `logging` | 0.9987, 1.0002 | 0.8489, 0.8474 | 0.9375, 0.9375 | 1.3700, 1.3633 |
| `markdown` | 0.9994, 1.0009 | 0.9518, 0.9495 | 0.8729, 0.8752 | 1.3929, 1.3964 |
| `protobuf` | 1.0026, 0.9970 | 0.9687, 0.9652 | 0.9258, 0.9263 | 1.3525, 1.3522 |

- **There was something to gain.** Hand-written reuse is below 0.90 on CPU/op in `dns` and `logging`. Alloy's patterns do not reach that reuse.
- **`GOGC=200` saves 6% to 13% of CPU** without a code change, for 35% to 39% more peak RSS.
- **The E/A' ratios are noise.** The binaries are identical, so intervals that miss 1.0 (such as `dns` CPU/op in session 2) show the size of the measurement noise, not an effect.
- **No workload is layout-sensitive.** Every A'/A interval for CPU/op, peak RSS and p99 lies inside 0.95 to 1.05.
- Four workloads are not a sample of Go programs. The result says that this tool, at this commit and with these flags, finds nothing in four ordinary uses of popular libraries.

## The three outcomes, kept separate

1. **Practical applicability:** 0 of 4 workloads pass, 0 of 22 sites rewritten (this document).
2. **Independent verification coverage:** see [`../120`](../120) and [`../172`](../172).
3. **Potential deterministic reclamation:** see [`../reclamation-128`](../reclamation-128). It is a separate figure and says nothing about speed.

## Validity of the sessions

- Governor `performance`, turbo disabled, CPUs 0 to 3, no throttling and no swap in every block. Load at the start was 0.92 and 0.21.
- One `dns` block in session 1 (index 16) was invalid: utilisation was 11.3% after it. It was replaced, as the protocol says. Session 2 had no invalid block.
- `ac_power` reads `no_mains_supply` because the machine is a desktop and reports no mains sensor. The runner accepts this.
- `go env` differs only in the temporary directory named in `GOGCCFLAGS`.

## Builds

Compile time in seconds. A, A' and E share one hash within a session. The hashes differ between sessions.

| Workload | Session | A | A' | E | SHA-256 of A, A' and E |
|---|---|---|---|---|---|
| `dns` | 1 | 8.25 | 8.13 | 8.18 | `9b13c658118214ef296a90598e56783659f4454b6e20f74878fb2116c05da298` |
| `dns` | 2 | 8.25 | 8.14 | 8.15 | `f0f318bfc9a7df51d20447cb889f78a4ae8308c51b8abfce57aa38b016ead9f5` |
| `logging` | 1 | 9.13 | 9.18 | 9.04 | `7eca03273e9ba20c07414f785c9097a94ef711c2d2548943b14a10ac05ba9366` |
| `logging` | 2 | 9.07 | 9.08 | 9.09 | `8900a540b2561e3d78c3a138d7ad693612f456be01d5b90e441f59cebeccf47e` |
| `markdown` | 1 | 5.39 | 5.36 | 5.31 | `ce67fce1d046799bed2c6f9b8f53695bcde74886d346f4e5781892cf4c4561af` |
| `markdown` | 2 | 5.38 | 5.31 | 5.33 | `162992415f49dcac3fe305bf7d5ab85edfc3a7494dcbea20d9bddc5552042451` |
| `protobuf` | 1 | 6.34 | 6.33 | 6.24 | `882459658a6b9037657eea333495087f41e79b5305679226c43bab3f0cc48fa3` |
| `protobuf` | 2 | 6.30 | 6.31 | 6.38 | `7fa36fdaed1592f0d4f9cb869d158fe782c6d3a170f7d6a8daf19c7f8ff9c0aa` |

Transformed bytes: 0. Eliminated bytes: none, and the differences the runner prints are noise between identical binaries. Candidate bytes were not measured: the reuse report lists sites without bytes.

## All ratios

**dns, session 1**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 0.9990 [0.9974, 1.0005] | 1.0007 [0.9922, 1.0093] | 0.9994 [0.9933, 1.0055] |
| E/A | 0.9985 [0.9967, 1.0003] | 1.0108 [0.9998, 1.0219] | 0.9951 [0.9891, 1.0011] |
| A'/A | 0.9995 [0.9978, 1.0013] | 1.0101 [1.0010, 1.0192] | 0.9957 [0.9897, 1.0018] |
| B/A | 0.8763 [0.8752, 0.8773] | 1.3924 [1.3800, 1.4049] | 0.5153 [0.5113, 0.5194] |
| C/A | 0.8748 [0.8734, 0.8763] | 1.0090 [1.0019, 1.0162] | 0.8152 [0.8076, 0.8230] |
| E/C | 1.1414 [1.1399, 1.1429] | 1.0018 [0.9906, 1.0131] | 1.2206 [1.2120, 1.2293] |

**dns, session 2**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 1.0018 [1.0004, 1.0032] | 0.9976 [0.9881, 1.0072] | 1.0023 [0.9976, 1.0070] |
| E/A | 1.0010 [0.9999, 1.0022] | 1.0056 [0.9974, 1.0137] | 1.0026 [0.9970, 1.0082] |
| A'/A | 0.9992 [0.9977, 1.0008] | 1.0080 [0.9971, 1.0189] | 1.0003 [0.9963, 1.0044] |
| B/A | 0.8761 [0.8750, 0.8772] | 1.3947 [1.3830, 1.4066] | 0.5269 [0.5230, 0.5307] |
| C/A | 0.8746 [0.8728, 0.8763] | 1.0028 [0.9933, 1.0124] | 0.8156 [0.8097, 0.8215] |
| E/C | 1.1446 [1.1430, 1.1462] | 1.0028 [0.9931, 1.0125] | 1.2293 [1.2203, 1.2384] |

**logging, session 1**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 0.9987 [0.9974, 0.9999] | 0.9937 [0.9862, 1.0013] | 1.0051 [0.9960, 1.0143] |
| E/A | 1.0019 [1.0005, 1.0033] | 1.0015 [0.9923, 1.0107] | 1.0036 [0.9946, 1.0126] |
| A'/A | 1.0032 [1.0023, 1.0041] | 1.0078 [0.9981, 1.0176] | 0.9984 [0.9916, 1.0053] |
| B/A | 0.9375 [0.9363, 0.9387] | 1.3700 [1.3576, 1.3825] | 0.3805 [0.3774, 0.3837] |
| C/A | 0.8489 [0.8477, 0.8501] | 0.9608 [0.9505, 0.9711] | 0.3134 [0.3111, 0.3157] |
| E/C | 1.1802 [1.1790, 1.1815] | 1.0424 [1.0342, 1.0505] | 3.2024 [3.1804, 3.2245] |

**logging, session 2**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 1.0002 [0.9966, 1.0038] | 0.9895 [0.9805, 0.9987] | 1.0039 [0.9930, 1.0150] |
| E/A | 0.9994 [0.9982, 1.0006] | 0.9978 [0.9893, 1.0065] | 1.0047 [0.9979, 1.0115] |
| A'/A | 0.9992 [0.9959, 1.0026] | 1.0084 [1.0004, 1.0164] | 1.0007 [0.9897, 1.0119] |
| B/A | 0.9375 [0.9365, 0.9386] | 1.3633 [1.3553, 1.3714] | 0.3960 [0.3880, 0.4043] |
| C/A | 0.8474 [0.8461, 0.8486] | 0.9640 [0.9556, 0.9725] | 0.3191 [0.3169, 0.3213] |
| E/C | 1.1795 [1.1781, 1.1809] | 1.0351 [1.0225, 1.0479] | 3.1487 [3.1258, 3.1717] |

**markdown, session 1**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 0.9994 [0.9979, 1.0009] | 0.9952 [0.9856, 1.0050] | 0.9980 [0.9944, 1.0017] |
| E/A | 0.9980 [0.9953, 1.0007] | 0.9939 [0.9844, 1.0035] | 0.9942 [0.9841, 1.0044] |
| A'/A | 0.9986 [0.9959, 1.0013] | 0.9987 [0.9888, 1.0086] | 0.9962 [0.9854, 1.0070] |
| B/A | 0.8729 [0.8703, 0.8754] | 1.3929 [1.3810, 1.4049] | 0.9549 [0.9442, 0.9658] |
| C/A | 0.9518 [0.9472, 0.9563] | 1.0000 [0.9916, 1.0086] | 0.9704 [0.9651, 0.9757] |
| E/C | 1.0486 [1.0416, 1.0555] | 0.9939 [0.9847, 1.0031] | 1.0245 [1.0103, 1.0390] |

**markdown, session 2**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 1.0009 [0.9989, 1.0029] | 0.9996 [0.9893, 1.0099] | 0.9973 [0.9929, 1.0017] |
| E/A | 1.0013 [0.9997, 1.0030] | 0.9997 [0.9893, 1.0102] | 0.9982 [0.9935, 1.0028] |
| A'/A | 1.0005 [0.9989, 1.0020] | 1.0001 [0.9903, 1.0100] | 1.0009 [0.9960, 1.0057] |
| B/A | 0.8752 [0.8740, 0.8765] | 1.3964 [1.3830, 1.4099] | 0.9609 [0.9575, 0.9644] |
| C/A | 0.9495 [0.9474, 0.9516] | 1.0002 [0.9929, 1.0076] | 0.9674 [0.9625, 0.9722] |
| E/C | 1.0546 [1.0524, 1.0569] | 0.9995 [0.9928, 1.0061] | 1.0318 [1.0282, 1.0354] |

**protobuf, session 1**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 1.0026 [1.0003, 1.0048] | 0.9880 [0.9800, 0.9960] | 1.0009 [0.9940, 1.0079] |
| E/A | 1.0011 [0.9983, 1.0039] | 0.9957 [0.9901, 1.0014] | 0.9953 [0.9857, 1.0050] |
| A'/A | 0.9986 [0.9963, 1.0008] | 1.0078 [0.9990, 1.0167] | 0.9944 [0.9864, 1.0025] |
| B/A | 0.9258 [0.9240, 0.9277] | 1.3525 [1.3413, 1.3637] | 0.9445 [0.9379, 0.9512] |
| C/A | 0.9687 [0.9659, 0.9715] | 0.9947 [0.9852, 1.0044] | 0.9765 [0.9667, 0.9864] |
| E/C | 1.0335 [1.0308, 1.0361] | 1.0010 [0.9910, 1.0110] | 1.0193 [1.0113, 1.0273] |

**protobuf, session 2**

| Ratio | CPU/op | Peak RSS | p99 |
|---|---|---|---|
| E/A' | 0.9970 [0.9905, 1.0035] | 0.9891 [0.9811, 0.9971] | 0.9941 [0.9821, 1.0063] |
| E/A | 0.9976 [0.9938, 1.0014] | 0.9963 [0.9904, 1.0022] | 0.9915 [0.9827, 1.0004] |
| A'/A | 1.0006 [0.9970, 1.0043] | 1.0073 [0.9993, 1.0154] | 0.9974 [0.9890, 1.0058] |
| B/A | 0.9263 [0.9241, 0.9286] | 1.3522 [1.3406, 1.3639] | 0.9416 [0.9330, 0.9503] |
| C/A | 0.9652 [0.9614, 0.9691] | 0.9937 [0.9848, 1.0028] | 0.9709 [0.9617, 0.9801] |
| E/C | 1.0335 [1.0315, 1.0356] | 1.0025 [0.9921, 1.0130] | 1.0213 [1.0152, 1.0274] |

The runner's other metrics are in `runner-analysis.json`.

## Files and commands

- `session1.json`, `session2.json`: raw output with machine details redacted (see below)
- `runner-analysis.json`: output of `runner analyse session1.json session2.json`
- `recompute.py`: a separate calculation that uses none of the runner's code. All 816 intervals it compares agree with the runner to within 1e-14.

```sh
python3 recompute.py session1.json session2.json runner-analysis.json
```

### Redaction

The published session files are not byte for byte the originals. At the owner's request these details were removed:

- CPU model, kernel version, `MemTotal` and boot id. The last three are replaced by a different placeholder in each session, so the runner's checks give the same answer as on the originals.
- Paths in `go env`, and the random part of the temporary directory in `GOGCCFLAGS`
- The home directory in every other path, now `$HOME`
- The time zone: times are converted to UTC

No measurement, checksum, binary hash, order, status or tool report entry was changed. `runner analyse` gives the same output on the originals and on the published files. The owner keeps the originals.

| File | SHA-256 |
|---|---|
| `session1.json`, original | `b45655daebcf9e57c0a57ef541e2a80e690aa8dacf69d3c3b6df7a68c273f3db` |
| `session2.json`, original | `9e38e5c4b1fe92add51aa3d43e627d1f6347f2b6f23cf372e06f28bc2202255f` |
| `session1.json`, published | `a290fbd6640cbb29c4724a902794b8822baf299811fa4569af9f3bc1da9a33d1` |
| `session2.json`, published | `991ec66cc093bcae48f0d531a7d43b33eed4697237ff0c4d4987c73867e9f9c5` |
