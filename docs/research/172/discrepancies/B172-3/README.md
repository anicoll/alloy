# B172-3: the native run reports a use after free where nothing was released

**Severity:** false alarm, on the safe side. No program changes its behaviour. **State:** open at `8c13d33`.

`calls_carried_retain` with the unmodified `-plan=reclaim` reports `use_after_free`. The tool declined the site, so nothing planned a release. The tracker falls back to a release at the end of the scope, and the alias `prev` outlives it. `testdata/native_reclaim_carried` does the same.

Because of this, a forced plan on `calls_carried_retain` or `calls_carried_masked_retain` names the same uses as the run without the seed, and shows nothing about the seed. Three entries of `known_discrepancies.json` belong here.

```sh
cd testdata/challenge172 && golife run -shadow=native -format=json -timeout=60s -plan=reclaim ./calls_carried_retain
```
