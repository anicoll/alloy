# B172-12: a package array of slots that starts with storage owned elsewhere

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |

| Case | Where the first slot value comes from | Stock Go | Rewritten |
|---|---|---|---|
| `gx_slots_tableinit_retain` | a literal that holds another package variable | `first value second` | `secondvalue second` |
| `gx_slots_pkgvar_retain` | a call in the initialiser | `first value second` | `secondvalue second` |
| `gx_slots_tableload_retain` | assignment from a field of a method result | `first value 636` | `secondvalue 636` |

```sh
go build -o /tmp/golife ./cmd/golife && cd testdata/challenge172_generic && /tmp/golife reuse -slots -out /tmp/b172-12 ./gx_slots_tableinit_retain && go run ./gx_slots_tableinit_retain && go run -overlay /tmp/b172-12/overlay.json ./gx_slots_tableinit_retain
```

**Why it is wrong in Go.** The first put replaces a slice that somebody else still holds. The rewritten put writes into that slice.

**What is seen from outside.** The same assignments to a slot array in a struct field are declined.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.
