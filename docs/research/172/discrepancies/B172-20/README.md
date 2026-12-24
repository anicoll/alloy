# B172-20: the inserted length variable takes another type than the length had

**Severity:** P0 for one program, whose rewrite builds and panics. The other seven do not build, which is loud: both tools exit with status 1. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default), `-typed`, `-regions`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Expected (stock Go), `ux_bytes_len_runeshift_safe` | `570802` |
| Actual (rewritten) | `panic: runtime error: makeslice: len out of range` |
| Emitted source | [`generated.diff`](generated.diff), and [`generated-loud.diff`](generated-loud.diff) for `ux_bytes_len_floatshift_safe` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-20
```

Use `B172-20-loud` for a program that no longer builds.

**Why it is wrong in Go.** As the length of `make`, an untyped constant or shift is converted to `int`. In `alloyReuseN := 'a' << s >> s` it takes the default type of the constant, here `rune`, which has 32 bits and overflows. A floating-point or complex constant gives a variable that is no length at all.

| Program | Flag | Length | Rewritten |
|---|---|---|---|
| `ux_bytes_len_runeshift_safe` | | shift of a rune | panics |
| `ux_bytes_len_floatshift_safe` | | shift of a float | does not build |
| `ux_bytes_len_floatconst_safe` | | float constant | does not build |
| `ux_bytes_len_iotaconst_safe` | | float constant with `iota` | does not build |
| `ux_typed_len_floatshift_safe` | `-typed` | shift of a float | does not build |
| `ux_typed_len_mixed_safe` | `-typed` | shift of a rune | does not build |
| `ux_region_len_shifts_safe` | `-regions` | shifts of a float and others | does not build |
| `ux_region_len_constants_safe` | `-regions` | complex and other constants | does not build |

The storage may be reused in all eight; only the inserted length is wrong. The cause is visible in the emitted source; the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program gets the lengths 97, 1 and 0 and then panics. Stock Go gives 97 every time.
