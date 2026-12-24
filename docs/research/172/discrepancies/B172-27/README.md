# B172-27: a call result or a copy makes the native run incomplete

**Severity:** gap in the evidence, no defect. No violation is reported and no program changes its behaviour. **State:** open.

The native run of a correct plan ends `incomplete` for each of these programs, for a shape that has nothing to do with a reference that is kept:

| Program | Shape |
|---|---|
| `yx_b_twice_safe` | `first := sum(b)`: the result is an integer, and the run says that it does not follow the identity through it |
| `yx_r_twice_safe` | the same, with two buffers |
| `yx_b_reentered_safe` | a call that also gets a pointer to a list of slices |
| `yx_n_slicekept_safe` | `held = append([]byte{}, b[1:3]...)` |
| `yx_n_slicekept_retain` | none. The buffer really outlives its variable, and the run says that it checks no release for it |

Since #180 the run of `yx_b_reentered_safe` observes 18 allocations instead of 14: the four slices that `*out = append(*out, []byte{b[0]})` puts straight into the list, with the four reads of them in `main`. The gaps and the 14 releases are the same, so it stays incomplete.

Incomplete is not clean, so nothing is hidden. The seeded plans on these programs are still caught. The first three have partners without the shape, `yx_n_twice_safe`, `yx_n_pair_safe` and `yx_n_reentered_safe`, whose runs are complete.

```sh
cd testdata/challenge172_calls && golife run -shadow=native -format=json -timeout=60s -plan=reclaim ./yx_b_twice_safe
```

**Plan and events.** [`plan.json`](plan.json) is the plan for the site, a buffer reuse. [`events.txt`](events.txt) is the native run of `yx_b_twice_safe`: each buffer has one release, after its last read.
