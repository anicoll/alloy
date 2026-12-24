# F120-4: two releases on one path

**Severity:** wrong plan. No program changes its behaviour, because nothing is freed. **State:** found by #120, open at `8c13d33`, ended by `da876fd` (#174), which declines the plan as `release_not_unique_on_path`.

`finish` reads the buffer on one branch and returns after both. [`plan.json`](plan.json) is what the baseline proposes for the buffer of `cf_release_branch/main.go:16`: a release after the read on line 9, and another at every return. The path through the branch has both.

[`events.txt`](events.txt) is the native run of that plan at the baseline. It does **not** show the two releases: the run says that it leaves the plan out, since it cannot map it to one parameter of `finish`, and releases both buffers at the end of `main`. So the plan is the only evidence of this defect. The seed `-plan-mutate=duplicate` shows that the native run notices a second release where it can follow the plan.
