# B172-8: a kept buffer in a nested block is missing from the report

**Severity:** gap in the report. The program keeps its behaviour and the storage is kept. **State:** open at `8c13d33` and at `da876fd` (#174).

| | |
|---|---|
| Case | `lx_r_conditional_retain`, `main.go:29:12`, `note := make([]byte, 3)` inside `if i != 1 { ... }` in the loop body |
| Tools | `golife reuse -regions`, `alloy build -optimise -regions`, and both with `-growth -slots -typed -regions` |
| Expected | the report lists the site and declines it, because `notes` keeps every `note` |
| Actual | the report lists only `main.go:25:12`, which is rewritten as allowed. It says nothing about line 29 |

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-8
```

The emitted source is in [`generated.diff`](generated.diff), and the command compares with it.

The case cannot use `accept_unmentioned`: its neighbour is rewritten, so the program is not the stock program. It is an entry of `known_discrepancies.json` instead, incomplete and without evidence.

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the site. [`events.txt`](events.txt) has the storage that the site gets, who keeps it and what is read later, in the stock program and in the rewritten one. Both programs have the same events for the buffer that the report leaves out: each round gets storage of its own.
