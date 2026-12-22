#!/usr/bin/env python3
"""Render the issue #128 tables from `golife coverage -reclamation -format=json`.

usage: summarise.py RESULTS_DIR > summary.md
"""
import glob, json, os, sys
from collections import defaultdict

d = sys.argv[1]
rows = []
for path in sorted(glob.glob(os.path.join(d, "*.json"))):
    if path.endswith(".metrics.json"):
        continue
    rep = json.load(open(path))
    rc = rep.get("reclamation")
    if not rc:
        continue
    rows.append((os.path.basename(path)[:-5], rep, rc))


def pct(n, total):
    return "%.1f%%" % (100.0 * n / total) if total else "n/a"


def prim(rc, cls):
    for c in rc["primary"]:
        if c["class"] == cls:
            return c["weight"]["bytes"]
    return 0


LIFETIME = ["stack_eligible", "reusable_storage", "unique_owner_lifetime", "transferred_ownership",
            "bounded_borrow_lifetime", "region_lifetime", "conditional_lifetime"]

print("# Deterministic reclamation feasibility: development workloads\n")
print("Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).")
print("Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.\n")

metrics = ["Baseline allocated bytes", "Known allocation identity", "Ownership understood", "Lifetime inferred",
           "Candidate retirement", "Independently evaluated", "Contract-dependent", "Runtime-assisted opportunity",
           "Unresolved", "Implicit operations", "Unmatched"]
print("| Metric | " + " | ".join(w for w, _, _ in rows) + " |")
print("|---|" + "---|" * len(rows))
table = defaultdict(list)
for w, rep, rc in rows:
    b = rc["baseline"]["bytes"]
    understood = sum(s["bytes"] for s in rc["sites"] if s["evidence"] not in ("none", "not_applicable"))
    candidate = sum(s["bytes"] for s in rc["sites"] if s["candidate_releases"] > 0 and s["primary"] != "already_eliminated")
    vals = {
        "Baseline allocated bytes": "%d" % b,
        "Known allocation identity": pct(b - prim(rc, "unmatched_allocation"), b),
        "Ownership understood": pct(understood, b),
        "Lifetime inferred": pct(sum(prim(rc, c) for c in LIFETIME), b),
        "Candidate retirement": pct(candidate, b),
        "Independently evaluated": pct(rc["independently_evaluated"]["bytes"], b),
        "Contract-dependent": pct(prim(rc, "conditional_lifetime"), b),
        "Runtime-assisted opportunity": pct(prim(rc, "runtime_bookkeeping_required"), b),
        "Unresolved": pct(prim(rc, "unresolved_lifetime"), b),
        "Implicit operations": pct(prim(rc, "implicit_allocation"), b),
        "Unmatched": pct(prim(rc, "unmatched_allocation"), b),
    }
    for m in metrics:
        table[m].append(vals[m])
for m in metrics:
    print("| %s | %s |" % (m, " | ".join(table[m])))

print("\n## Primary class by workload (share of baseline bytes)\n")
classes = [c["class"] for c in rows[0][2]["primary"]] if rows else []
print("| Class | " + " | ".join(w for w, _, _ in rows) + " | pooled |")
print("|---|" + "---|" * (len(rows) + 1))
total = sum(rc["baseline"]["bytes"] for _, _, rc in rows)
for c in classes:
    vals = [pct(prim(rc, c), rc["baseline"]["bytes"]) for _, _, rc in rows]
    pooled = sum(prim(rc, c) for _, _, rc in rows)
    print("| %s | %s | %s |" % (c, " | ".join(vals), pct(pooled, total)))

print("\n## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)\n")
ids = [s["id"] for s in rows[0][2]["strategies"]] if rows else []
names = {s["id"]: s["name"] for s in rows[0][2]["strategies"]} if rows else {}
print("| Strategy | " + " | ".join(w for w, _, _ in rows) + " | pooled |")
print("|---|" + "---|" * (len(rows) + 1))
for sid in ids:
    vals, pooled = [], 0
    for _, _, rc in rows:
        s = next(x for x in rc["strategies"] if x["id"] == sid)
        v = pct(s["weight"]["bytes"], rc["baseline"]["bytes"])
        if s.get("applicable") is not None:
            v += " (qualifies)" if s["applicable"] else " (no)"
        vals.append(v)
        pooled += s["weight"]["bytes"]
    print("| %s %s | %s | %s |" % (sid, names[sid].split(" (")[0], " | ".join(vals), pct(pooled, total)))

print("\n## Unresolved and implicit cost by primary blocker (pooled bytes)\n")
blk, grp = defaultdict(int), {}
groups = defaultdict(int)
for _, _, rc in rows:
    for c in rc["primary_blockers"]:
        blk[c["class"]] += c["weight"]["bytes"]
        grp[c["class"]] = c.get("group", "")
    for c in rc["blocker_groups"]:
        groups[c["class"]] += c["weight"]["bytes"]
print("| Blocker | Group | Bytes | Share of pooled baseline |")
print("|---|---|---|---|")
for k, v in sorted(blk.items(), key=lambda kv: -kv[1]):
    print("| %s | %s | %d | %s |" % (k, grp[k], v, pct(v, total)))
print("\n| Blocker group | Bytes | Share |")
print("|---|---|---|")
for k, v in sorted(groups.items(), key=lambda kv: -kv[1]):
    print("| %s | %d | %s |" % (k, v, pct(v, total)))

print("\n## GC classes (pooled bytes)\n")
gc = defaultdict(int)
for _, _, rc in rows:
    for c in rc["gc_classes"]:
        gc[c["class"]] += c["weight"]["bytes"]
print("| Class | Bytes | Share |")
print("|---|---|---|")
for k, v in sorted(gc.items(), key=lambda kv: -kv[1]):
    print("| %s | %d | %s |" % (k, v, pct(v, total)))

print("\n## Outstanding obligations (pooled bytes of sites carrying each)\n")
ob = defaultdict(int)
for _, _, rc in rows:
    for c in rc.get("outstanding_obligations") or []:
        ob[c["class"]] += c["weight"]["bytes"]
print("| Obligation | Bytes |")
print("|---|---|")
for k, v in sorted(ob.items(), key=lambda kv: -kv[1]):
    print("| %s | %d |" % (k, v))
