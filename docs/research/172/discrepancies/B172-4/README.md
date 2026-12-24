# B172-4: the native run reports unknown_access as a violation for a correct program

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** the false alarm is gone since #179. The run is now `incomplete`, which is not a pass either, so the entry stays with the new result.

Storage the tracker did not see allocated is now the gap `storage used at … was not seen allocated`, not a violation. What follows describes `8c13d33` and `da876fd` (#174).

`slots_generations_safe` with the unmodified `-plan=slots` reports `unknown_access` as a violation. The trigger is a value converted with `[]byte("...")`; with `make` the run has no violation. The harness therefore does not count `unknown_access` as catching a fault.

```sh
cd testdata/challenge172 && golife run -shadow=native -format=json -timeout=60s -plan=slots ./slots_generations_safe
```

**Plan and events.** [`plan.json`](plan.json) is the plan of the baseline for the slots. [`events.txt`](events.txt) is the native run at the baseline. The one release that the plan makes (`entry_retire`) is right. The accesses that are reported are of values that the tracker never saw allocated.
