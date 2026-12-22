# B172-11: an old slot value read through an interface is not seen when the slots are a package array

**Severity:** P0, silent change of output under `-slots`. **State:** reproduced, not a hypothesis. Open at `8c13d33`.

| | |
|---|---|
| Strategy and flags | slots; `golife reuse -slots`, `alloy build -optimise -slots` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |

| Case | Reader | Stock Go | Rewritten |
|---|---|---|---|
| `gx_slots_tableiface_retain` | an interface method | `first value 636` | `secondvalue 636` |
| `gx_slots_tablegeneric_retain` | a method called through a type parameter | `first value first value 636` | `first value secondvalue 636` |

```sh
go build -o /tmp/golife ./cmd/golife && cd testdata/challenge172_generic && /tmp/golife reuse -slots -out /tmp/b172-11 ./gx_slots_tableiface_retain && go run ./gx_slots_tableiface_retain && go run -overlay /tmp/b172-11/overlay.json ./gx_slots_tableiface_retain
```

**Why it is wrong in Go.** The reader returns the slot value, the caller holds it over the next put and prints it afterwards.

**What is seen from outside.** The slots are a package variable, so the receiver of the reader does not lead to them. Where it does, the site is declined (`gx_slots_ifaceget_retain`, `gx_slots_desk_retain`). In B172-6 the put, not the read, is behind the dynamic call.

The cause is described from outside: the analyser was not read. The reproducers are the challenge programs themselves; none was reduced further.

**Event evidence.** Not collected.
