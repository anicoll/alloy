# B172-8: a kept buffer in a nested block is missing from the report

**Severity:** gap in the report. The program keeps its behaviour and the storage is kept. **State:** open at `8c13d33`.

| | |
|---|---|
| Case | `lx_r_conditional_retain`, `main.go:29:12`, `note := make([]byte, 3)` inside `if i != 1 { ... }` in the loop body |
| Tools | `golife reuse -regions`, `alloy build -optimise -regions`, and both with `-growth -slots -typed -regions` |
| Expected | the report lists the site and declines it, because `notes` keeps every `note` |
| Actual | the report lists only `main.go:25:12`, which is rewritten as allowed. It says nothing about line 29 |

```sh
cd testdata/challenge172_loops && golife reuse -regions -out /tmp/b172-8 ./lx_r_conditional_retain
```

The case cannot use `accept_unmentioned`: its neighbour is rewritten, so the program is not the stock program. It is an entry of `known_discrepancies.json` instead, incomplete and without evidence.
