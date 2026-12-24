#!/usr/bin/env python3
"""Recompute the holdout v2 gate from the raw session files.

Uses none of the runner's code. Run from this directory:

    python3 recompute.py session1.json session2.json runner-analysis.json

It prints the tables of README.md and compares every interval with the
runner's own analysis.
"""

import json
import math
import statistics
import sys

T_975_19 = 2.093024054408263
WORKLOADS = ["dns", "logging", "markdown", "protobuf"]
RATIOS = [("E", "A'"), ("E", "A"), ("A'", "A"), ("B", "A"), ("C", "A"), ("E", "C")]
CPU, RSS, P99 = "cpu_ns_per_op", "peak_rss_bytes", "p99_ns"


def interval(blocks, num, den, metric):
    d = [math.log(b[num][metric] / b[den][metric]) for b in blocks]
    mean = statistics.mean(d)
    half = T_975_19 * statistics.stdev(d) / math.sqrt(len(d))
    return math.exp(mean), math.exp(mean - half), math.exp(mean + half)


def valid_blocks(session, workload):
    blocks = [
        {r["config"]: r["metrics"] for r in b["runs"]}
        for b in session["attempted_blocks"]
        if b["workload"] == workload and b["status"] == "valid"
    ]
    assert len(blocks) == 20, (workload, len(blocks))
    return blocks


def main(paths, analysis_path):
    sessions = [json.load(open(p)) for p in paths]
    analysis = {w["name"]: w for w in json.load(open(analysis_path))["workloads"]}
    worst, compared, passed = 0.0, 0, []
    for w in WORKLOADS:
        gate = {CPU: True, RSS: True, P99: True}
        for i, session in enumerate(sessions):
            blocks = valid_blocks(session, w)
            hashes = {b["sha256"] for b in session["builds"][w]["builds"].values()}
            sums = {
                r["checksum"]
                for b in session["attempted_blocks"]
                if b["workload"] == w
                for r in b["runs"]
            }
            print(f"\n{w}, session {i + 1}: A, A', E hashes {len(hashes)}, checksums {len(sums)}")
            for num, den in RATIOS:
                cells = []
                for m in (CPU, RSS, P99):
                    e, lo, hi = interval(blocks, num, den, m)
                    cells.append(f"{e:.4f} [{lo:.4f}, {hi:.4f}]")
                print(f"| {num}/{den} | " + " | ".join(cells) + " |")
            gate[CPU] &= interval(blocks, "E", "A'", CPU)[2] < 0.90
            gate[RSS] &= interval(blocks, "E", "A'", RSS)[2] < 0.80
            gate[P99] &= interval(blocks, "E", "A'", P99)[0] <= 1.05

            theirs = analysis[w]["sessions"][i]
            groups = [("E", "A'", theirs["adjusted"])]
            groups += [(n, d, theirs["ratios"][f"{n}/{d}"]) for n, d in RATIOS[1:]]
            for num, den, metrics in groups:
                for m, r in metrics.items():
                    if any(b[c][m] <= 0 for b in blocks for c in (num, den)):
                        continue
                    mine = interval(blocks, num, den, m)
                    for x, y in zip(mine, (r["estimate"], r["lo"], r["hi"])):
                        worst = max(worst, abs(x - y))
                    compared += 1
        if (gate[CPU] or gate[RSS]) and gate[P99]:
            passed.append(w)
    print(f"\nlimits met by {len(passed)} of 4 workloads: {passed}")
    print(f"{compared} intervals compared with the runner, largest difference {worst:.1e}")


if __name__ == "__main__":
    main(sys.argv[1:3], sys.argv[3])
