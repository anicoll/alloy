# PERF-002: percentile bootstrap of the median is far narrower than the between-run spread

Data: ../perf/analysis-paired.txt (my analysis, `t95` is a t interval on log paired ratios, `boot95` is a
percentile bootstrap of the median of the same ratios, like bench/pair/main.go:224), raw runs in
../perf/*/raw.json.

httpreq E-generated CPU/op ratio, same revision, same script, 20 pairs each:

| session | load avg | bench/pair CI style (boot95 median) | t95 on log ratio |
|---|---|---|---|
| loaded (other reviewers running) | 3.5 | [0.923, 0.935] | [0.904, 0.966] |
| quiet | 1.1 | [0.928, 0.938] | [0.930, 0.939] |

Recorded sessions (bench/RESULTS-v2.md, bench/results/v2): original 0.888 [0.849, 0.925]; rerun
0.929 [0.925, 0.937]. The second interval does not overlap the first's point estimate: the CI covers
only within-session noise.
