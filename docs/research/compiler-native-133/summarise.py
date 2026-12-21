#!/usr/bin/env python3
"""Summarise compiler-native-133 fixture results (issue #133).

Reads results/<fixture>.analyse.json and results/<fixture>.coverage.json
written by reproduce.sh and emits results/summary.json plus a markdown
table on stdout. Counts only facts in the two JSON reports; interpretation
lives in evaluation.md.
"""
import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent
RESULTS = ROOT / "results"
FIXTURES = ["closures", "append", "interfaces", "generics", "goroutines"]


def load(name):
    with open(RESULTS / name) as f:
        return json.load(f)


def main():
    summary = {}
    rows = []
    for fx in FIXTURES:
        analyse = load(f"{fx}.analyse.json")
        coverage = load(f"{fx}.coverage.json")
        esc = coverage.get("escape_info") or {}
        decisions = {}
        for s in analyse["sites"]:
            decisions[s["decision"]] = decisions.get(s["decision"], 0) + 1
        # Sites the stock compiler keeps off the heap although the
        # lifetime analyser called them candidate/iteration_candidate:
        # public diagnostics changed the heap classification, not safety.
        reclassified = 0
        analyse_by_id = {s["id"]: s["decision"] for s in analyse["sites"]}
        for s in coverage.get("site_attributions", []):
            if s["category"] == "stack" and analyse_by_id.get(s["id"]) in (
                "candidate",
                "iteration_candidate",
                "region_candidate",
            ):
                reclassified += 1
        unknown_to_stack = sum(
            1
            for s in coverage.get("site_attributions", [])
            if s["category"] == "stack" and analyse_by_id.get(s["id"]) == "unknown"
        )
        entry = {
            "static_sites": coverage["static_sites"],
            "heap_sites": coverage["heap_sites"],
            "excluded_non_heap": coverage["excluded_non_heap_sites"],
            "decisions": decisions,
            "categories": coverage["sites_by_category"],
            "escape": {
                "total": esc.get("total", 0),
                "escapes_to_heap": esc.get("escapes_to_heap", 0),
                "leaking_param": esc.get("leaking_param", 0),
                "does_not_escape": esc.get("does_not_escape", 0),
                "inline": esc.get("inline", 0),
                "matched_diagnostics": esc.get("matched_diagnostics", 0),
                "ambiguous_diagnostics": esc.get("ambiguous_diagnostics", 0),
                "unmatched_diagnostics": esc.get("unmatched_diagnostics", 0),
                "matched_sites": esc.get("matched_sites", 0),
            },
            "reclassified_to_stack": reclassified,
            "unknown_to_stack": unknown_to_stack,
            "fingerprint": analyse["fingerprint"],
            "build": analyse["build"],
        }
        summary[fx] = entry
        e = entry["escape"]
        rows.append(
            "| {fx} | {sites} | {unknown} | {esc_total} | {matched} | {amb} | {unm} | {reclass} | {u2s} |".format(
                fx=fx,
                sites=entry["static_sites"],
                unknown=decisions.get("unknown", 0),
                esc_total=e["total"],
                matched=e["matched_diagnostics"],
                amb=e["ambiguous_diagnostics"],
                unm=e["unmatched_diagnostics"],
                reclass=reclassified,
                u2s=unknown_to_stack,
            )
        )
    with open(RESULTS / "summary.json", "w") as f:
        json.dump(summary, f, indent=2, sort_keys=True)
        f.write("\n")
    print("| fixture | SSA sites | unknown | -m diagnostics | matched | ambiguous | unmatched | candidate to stack | unknown to stack |")
    print("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
    print("\n".join(rows))
    return 0


if __name__ == "__main__":
    sys.exit(main())
