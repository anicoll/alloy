# B172-18: the report leaves out a buffer declared together with another value

**Severity:** missing evidence, on the safe side: the source is unchanged and the program is the stock program. **State:** open at `8c13d33` and at `da876fd` (#174).

| | |
|---|---|
| Strategy and flags | bytes (default); `golife reuse`, `alloy analyse` |
| Revision | `8c13d337a9198ba1ea8a3828635b3e5f48f5c486`, go1.27.5 linux/amd64. Older revisions were not checked |
| Cases | `nx_two_value_shadow`, `nx_pkg_name_shadow`, `nx_recv_field_shadow` |
| Expected | the `make` in a statement like `buf, src := make([]byte, len(src)), src[:1]` is rewritten or declined with a reason |
| Actual | the report does not mention it |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-18
```

No source is changed, so there is no diff.

[B172-8](../B172-8/README.md) is another buffer that the report leaves out. These programs may reuse the storage, so nothing unsafe follows; they also show nothing about the names they were written for.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site, a buffer reuse, but `golife reuse` neither rewrites nor names it. The program that runs is the stock program, so there are no events of a rewrite.
