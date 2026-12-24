# B172-3: the native run reports a use after free where nothing was released

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** the false alarm is gone since #179. The run is now `incomplete`, which is not a pass either, so the entry stays with the new result.

The tracker no longer treats the end of the scope as a release when a variable outside it still holds the storage. It names the gap `storage allocated at main.go:25 outlives its variable's scope at main.go:29`. The forced plan still reports the use after its release at line 28, and the run without the seed no longer names that use. What follows describes `8c13d33` and `da876fd` (#174).

`calls_carried_retain` with the unmodified `-plan=reclaim` reports `use_after_free`. The tool declined the site, so nothing planned a release. The tracker falls back to a release at the end of the scope, and the alias `prev` outlives it. `testdata/native_reclaim_carried` does the same.

Because of this, a forced plan on `calls_carried_retain` or `calls_carried_masked_retain` names the same uses as the run without the seed. The report still tells the two apart: its `plan_sites` give the line of the seeded release (28), the messages name that line as the release of the storage, and without the seed they name line 29. The harness attributes the use to the seed by that line. Earlier it did not, and had two more entries on record here. The false alarm of the run without a seed is the one entry that is left.

```sh
cd testdata/challenge172 && golife run -shadow=native -format=json -timeout=60s -plan=reclaim ./calls_carried_retain
```

**Plan and events.** [`events.txt`](events.txt) is the native run at the baseline. [`plan.json`](plan.json) is the plan of the baseline for the site, a decline for `back_edge_alias`: the release in the run is the one at the end of the scope.
