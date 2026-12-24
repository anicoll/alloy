# B172-16: a record that a callee stores through the record itself is reused

**Severity:** P0, silent change of output; one program panics. **State:** reproduced. Open at `8c13d33`, ended by `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | `-typed`; `golife reuse`, `alloy build -optimise` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Site | a record, or a slice of records, allocated in a loop |
| Expected (stock Go), `nx_t_owner_first` | `1 3` |
| Actual (rewritten) | `0 0` |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-16
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

**Why it is wrong in Go.** An object that outlives the loop holds the record of an earlier round, so that record must stay as it was.

**What the programs have in common.** The record gets to that object only by way of one of its own fields, for example an owner that the record points to, or a pointer to itself that a callee stored.

| Case | Holder |
|---|---|
| `nx_t_owner_first`, `nx_t_owner_through_self`, `nx_t_owner_deep` | the owner that the record names |
| `nx_t_lib_owner_param` | the same in an imported library, which is the package that was analysed |
| `nx_t_shared_slice`, `nx_t_pointer_to_slot` | a slice, or a variable, that a field of the record points to |
| `nx_t_ring_insert`, `nx_t_elements_head` | a linked list |
| `nx_t_line_two_funcs` | a slice that is given `r.self`. Written for shared source positions, which are not the cause: it fails without the line directives too |

The rewrite also clears the record at the end of a round, so a kept record reads as zero and not as the last one.

The cause is described from outside: the analyser was not read.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. The rewritten program makes the storage again while it is kept.
