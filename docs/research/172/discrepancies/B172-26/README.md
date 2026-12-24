# B172-26: the native run reports a use after free when a call returns one of its arguments

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** the false alarm is gone since #184. The run is now `incomplete`, which is not a pass either, so the entry stays with the new result.

The tracker now compares the storage that `best` holds with that of `b` when the program runs. It names two gaps: `b`'s storage `outlives its variable's scope at main.go:27`, and the first value of `best` `was replaced at main.go:26 by the result of a call that received it`. What follows describes `d04e095` and earlier.

`yx_b_argsswapped_retain` keeps the longer of two buffers with `best = join(b, best)`. The tracker does not know that the result of `join` is one of its arguments. It takes the call for the end of the old value of `best`, and the end of the round for a release of `b`, although `best` may hold it. The next round reads `best`, and the run reports `use_after_free`, one `double_release` and one `outstanding_release`.

The site is declined, so no plan releases anything. `6e165b9` and `dd54ac5` give the same report.

```sh
cd testdata/challenge172_calls && golife run -shadow=native -format=json -timeout=60s -plan=reclaim ./yx_b_argsswapped_retain
```

**Plan and events.** [`events.txt`](events.txt) is the native run. [`plan.json`](plan.json) is the plan for the site, a decline for `back_edge_alias`, so the releases in the run are those at the end of the scope.
