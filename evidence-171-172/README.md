# Raw material behind #171 and #172

Not for main. Kept on this branch so that the evidence of #174 can be repeated.

- `p0/`: reproducers of every confirmed silent change and report fault, by round. All of them are closed on main at da876fd unless a README there says otherwise. `-slots` programs still fail with `ALLOY_UNSAFE_SLOTS=1`.
- `evidence/<sha>/`: output of #172's wide mode against that revision of #171.
- `tools/aliasgen`: random programs built to alias, stock against rewritten (README inside).
- `tools/sweep`: ground truth for `golife regions`: what outsiders can reach without the root.
- `tools/region-recursion`, `tools/holders`, `tools/oracle-by-hand.py`, `tools/regions_na.go.txt`: generators and the check that reuses by hand exactly what the region analysis alone accepts.
- `review-*.md`, `harness-review.md`: reviews of single steps.

The scripts name directories under `/tmp` of the machine they ran on. Change those paths first.
