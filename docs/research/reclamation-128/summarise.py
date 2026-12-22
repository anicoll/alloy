#!/usr/bin/env python3
"""Render the issue #128 tables from `golife coverage -reclamation -format=json`.

usage: summarise.py RESULTS_DIR > summary.md

Pooled columns weight each workload by its (arbitrary) operation count, so
they rank causes within this corpus only. The mean column gives every
workload equal weight.
"""
import glob, json, os, sys
from collections import defaultdict

d = sys.argv[1]
rows = []
for path in sorted(glob.glob(os.path.join(d, "*.json"))):
    if path.endswith((".metrics.json", ".full.json")):
        continue
    rep = json.load(open(path))
    rc = rep.get("reclamation")
    if not rc:
        continue
    rows.append((os.path.basename(path)[:-5], rep, rc))


def pct(n, total):
    return "%.1f%%" % (100.0 * n / total) if total else "n/a"


def mean(parts):
    return "%.1f%%" % (sum(100.0 * n / t for n, t in parts if t) / len(parts)) if parts else "n/a"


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
           "Candidate retirement (unconditional)", "Candidate retirement (contract-dependent)", "Independently evaluated", "Contract-dependent", "Runtime-assisted opportunity",
           "Unresolved", "Implicit operations", "Unmatched"]
print("| Metric | " + " | ".join(w for w, _, _ in rows) + " |")
print("|---|" + "---|" * len(rows))
table = defaultdict(list)
for w, rep, rc in rows:
    b = rc["baseline"]["bytes"]
    understood = sum(s["bytes"] for s in rc["sites"] if s["evidence"] not in ("none", "not_applicable"))
    vals = {
        "Baseline allocated bytes": "%d" % b,
        "Known allocation identity": pct(b - prim(rc, "unmatched_allocation"), b),
        "Ownership understood": pct(understood, b),
        "Lifetime inferred": pct(sum(prim(rc, c) for c in LIFETIME), b),
        "Candidate retirement (unconditional)": pct(rc["candidate_retirement_unconditional"]["bytes"], b),
        "Candidate retirement (contract-dependent)": pct(rc["candidate_retirement_conditional"]["bytes"], b),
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
print("| Class | " + " | ".join(w for w, _, _ in rows) + " | mean | pooled |")
print("|---|" + "---|" * (len(rows) + 2))
total = sum(rc["baseline"]["bytes"] for _, _, rc in rows)
for c in classes:
    vals = [pct(prim(rc, c), rc["baseline"]["bytes"]) for _, _, rc in rows]
    pooled = sum(prim(rc, c) for _, _, rc in rows)
    print("| %s | %s | %s | %s |" % (c, " | ".join(vals), mean([(prim(rc, c), rc["baseline"]["bytes"]) for _, _, rc in rows]), pct(pooled, total)))

print("\n## Hypothetical strategies (share of baseline bytes; nothing implemented or proven)\n")
ids = [s["id"] for s in rows[0][2]["strategies"]] if rows else []
names = {s["id"]: s["name"] for s in rows[0][2]["strategies"]} if rows else {}
print("| Strategy | " + " | ".join(w for w, _, _ in rows) + " | mean | pooled |")
print("|---|" + "---|" * (len(rows) + 2))
for sid in ids:
    vals, pooled, parts = [], 0, []
    for _, _, rc in rows:
        s = next(x for x in rc["strategies"] if x["id"] == sid)
        v = pct(s["weight"]["bytes"], rc["baseline"]["bytes"])
        if s.get("applicable") is not None:
            v += " (qualifies)" if s["applicable"] else " (no)"
        vals.append(v)
        pooled += s["weight"]["bytes"]
        parts.append((s["weight"]["bytes"], rc["baseline"]["bytes"]))
    print("| %s %s | %s | %s | %s |" % (sid, names[sid].split(" (")[0], " | ".join(vals), mean(parts), pct(pooled, total)))

print("\n## Cost without an established lifetime, by primary blocker\n")
print("Unresolved, runtime-assisted, implicit and unmatched cost. One primary blocker per byte.\n")
blk, grp = defaultdict(int), {}
blkparts = defaultdict(dict)
groups = defaultdict(int)
for w, _, rc in rows:
    for c in rc["primary_blockers"]:
        blk[c["class"]] += c["weight"]["bytes"]
        blkparts[c["class"]][w] = pct(c["weight"]["bytes"], rc["baseline"]["bytes"])
        grp[c["class"]] = c.get("group", "")
    for c in rc["blocker_groups"]:
        groups[c["class"]] += c["weight"]["bytes"]
print("| Blocker | Group | " + " | ".join(w for w, _, _ in rows) + " | pooled |")
print("|---|" + "---|" * (len(rows) + 2))
for k, v in sorted(blk.items(), key=lambda kv: -kv[1]):
    print("| %s | %s | %s | %s |" % (k, grp[k], " | ".join(blkparts[k].get(w, "0.0%") for w, _, _ in rows), pct(v, total)))
print("\n| Blocker group | Bytes | Share |")
print("|---|---|---|")
for k, v in sorted(groups.items(), key=lambda kv: -kv[1]):
    print("| %s | %d | %s |" % (k, v, pct(v, total)))

print("\n## Upper bound on what lifting one blocker could recover\n")
print("Bytes whose every blocker is the named one: the most a single added capability could move, if nothing else then blocked those sites. Overlapping blockers are not split.\n")
sole = defaultdict(lambda: defaultdict(int))
for w, _, rc in rows:
    for x in rc["sites"]:
        if x["primary"] in ("unresolved_lifetime", "runtime_bookkeeping_required"):
            codes = {b["code"] for b in x.get("blockers") or []}
            if len(codes) == 1:
                sole[codes.pop()][w] += x["bytes"]
    for c in rc["unattributed"]:
        sole[c["class"]][w] += c["weight"]["bytes"]
    sole["model_unsupported"][w] += prim(rc, "implicit_allocation")
print("| Blocker | " + " | ".join(w for w, _, _ in rows) + " | mean |")
print("|---|" + "---|" * (len(rows) + 1))
for k in sorted(sole, key=lambda k: (-sum(sole[k][w] / rc["baseline"]["bytes"] for w, _, rc in rows), k)):
    parts = [(sole[k][w], rc["baseline"]["bytes"]) for w, _, rc in rows]
    print("| %s | %s | %s |" % (k, " | ".join(pct(n, t) for n, t in parts), mean(parts)))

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

runs = [(w, os.path.join(d, "..", w + ".run.json")) for w, _, _ in rows]
runs = [(w, json.load(open(p))) for w, p in runs if os.path.exists(p)]
if runs:
    print("\n## Collector cost in one ordinary run (descriptive, not a benchmark)\n")
    print("Default GC settings, no profiling, one process on a shared machine. Scannable is the pointer-bearing heap, stack and global space at the last collection: what one cycle walks.\n")
    print("| Workload | Allocated | Objects | GC cycles | GC CPU share | Scannable | Live heap at end | Peak RSS |")
    print("|---|---|---|---|---|---|---|---|")
    for w, r in runs:
        print("| %s | %.1f MB | %d | %d | %.1f%% | %.2f MB | %.2f MB | %.1f MB |" % (
            w, r["alloc_bytes_total"] / 1e6, r["alloc_objects_total"], r["gc_cycles"],
            100.0 * r["gc_cpu_sec"] / r["cpu_sec"] if r["cpu_sec"] else 0,
            r["scannable_bytes"] / 1e6, r["live_heap_bytes"] / 1e6, r["peak_rss_kb"] / 1e3))
