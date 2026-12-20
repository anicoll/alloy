#!/usr/bin/env python3
"""Render the mutation results directory as a markdown table.
usage: report.py RESULTS_DIR [RESULTS_DIR ...]"""
import glob, json, os, sys

rows = []
for d in sys.argv[1:]:
    for f in sorted(glob.glob(os.path.join(d, "M*.json"))):
        rows.append(json.load(open(f)))
rows.sort(key=lambda r: r["id"])
print("| ID | Mutation class | Change | Unit/integration tests | Difftest (poison oracle) | Model checker | Native | Reuse differential | Verdict |")
print("|---|---|---|---|---|---|---|---|---|")
for r in rows:
    if r.get("status") != "ok":
        print("| %s | %s | %s | %s | | | | | %s |" % (r["id"], r["cls"], r["desc"], "", r.get("status")))
        continue
    t = r["tests_stage1"]
    if t == "survived":
        t = "survived stage 1; full suite: " + str(r.get("tests_full"))
    else:
        t = "killed (%s)" % ", ".join(r.get("tests_stage1_by", [])[:1])
    d = r["difftest"] + (" (+%d unsafe)" % r["difftest_new_unsafe"] if r["difftest_new_unsafe"] else "")
    d += " [%d/%d programs changed]" % (r["decision_changed"], r["replay_programs"])
    m = "changed on %d programs" % r["model_violation_changes"] if r["model_violation_changes"] else "no change"
    n = r["native"]
    lp = r.get("difftest_loop", "n/a")
    if r.get("loop_diverged") is not None:
        lp += " (%s diverged)" % r["loop_diverged"]
    killed = (r["tests_stage1"] == "killed" or r.get("tests_full") == "killed")
    layers = [x for x, ok in (("tests", killed), ("difftest", r["difftest"] == "killed"), ("native", r["native"] == "killed"), ("reuse-diff", r.get("difftest_loop") == "killed")) if ok]
    v = "killed by " + "+".join(layers) if layers else "SURVIVED"
    print("| %s | %s | %s | %s | %s | %s | %s | %s | %s |" % (r["id"], r["cls"], r["desc"], t, d, m, n, lp, v))
