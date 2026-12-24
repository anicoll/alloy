# B172-26: the native run reports a use after free when a call returns one of its arguments

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** open. It is to be fixed in the native tracker, after #181.

`yx_b_argsswapped_retain` keeps the longer of two buffers with `best = join(b, best)`. The tracker does not know that the result of `join` is one of its arguments. It takes the call for the end of the old value of `best`, and the end of the round for a release of `b`, although `best` may hold it. The next round reads `best`, and the run reports `use_after_free`, one `double_release` and one `outstanding_release`.

The site is declined, so no plan releases anything. `6e165b9` and `dd54ac5` give the same report.

```sh
cd testdata/challenge172_calls && golife run -shadow=native -format=json -timeout=60s -plan=reclaim ./yx_b_argsswapped_retain
```

**Plan and events.** [`events.txt`](events.txt) is the native run. [`plan.json`](plan.json) is the plan for the site, a decline for `back_edge_alias`, so the releases in the run are those at the end of the scope.
