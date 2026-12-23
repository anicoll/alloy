# B172-4: the native run reports unknown_access as a violation for a correct program

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** open at `8c13d33` and at `da876fd` (#174).

`slots_generations_safe` with the unmodified `-plan=slots` reports `unknown_access` as a violation. The trigger is a value converted with `[]byte("...")`; with `make` the run has no violation. The harness therefore does not count `unknown_access` as catching a fault.

```sh
cd testdata/challenge172 && golife run -shadow=native -format=json -timeout=60s -plan=slots ./slots_generations_safe
```
