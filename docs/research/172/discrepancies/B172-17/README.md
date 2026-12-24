# B172-17: under -typed, new with a value argument gives source that does not build

**Severity:** loud failure, not a P0: both tools exit with status 1 and no program is built. A package loaded together with such a loop gets no program either. **State:** open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | `-typed`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Cases | `nx_t_new_value`, `nx_t_new_proto_value`, `nx_t_new_literal_value` |
| Expected | the site is rewritten or declined |
| Actual | `base (local variable) is not a type`; for the literal, `formatting rewritten source: 15:18: expected ';', found '{'` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-17
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

Since Go 1.26 the argument of `new` may be an expression; the record then starts as a copy of that value. The rewritten source uses the argument as a type. A repair of the spelling alone would reset the record to zero, which `if_reused` of these cases would show.

The three programs run alone, because each would end its whole batch.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. The rewritten program does not build, so there are no events.
