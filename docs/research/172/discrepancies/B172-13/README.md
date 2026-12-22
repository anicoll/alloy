# B172-13: one buffer in several slots

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Case | `gx_slots_broadcast_retain`, `main.go:17:7` |
| Expected (stock Go) | `636 first value` |
| Actual (rewritten) | `636 secondvalue` |

```sh
go build -o /tmp/golife ./cmd/golife && cd testdata/challenge172_generic && /tmp/golife reuse -slots -out /tmp/b172-13 ./gx_slots_broadcast_retain && go run ./gx_slots_broadcast_retain && go run -overlay /tmp/b172-13/overlay.json ./gx_slots_broadcast_retain
```

**Why it is wrong in Go.** `Fill` stores one buffer in every slot, in a loop. A later `Put` replaces slot 0 only, and slot 1 still holds the buffer that the rewritten `Put` writes into.

**What is seen from outside.** Two stores of one value written out in a row are declined (`sx_dupslot_retain`), and so is the generic form of this loop (`gx_slots_broadcastgen_retain`).

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.
