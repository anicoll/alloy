#!/usr/bin/env python3
"""Render the issue #128 tables from `golife coverage -reclamation -format=json`.

usage: summarise.py RESULTS_DIR > summary.md

Pooled columns weight each workload by its (arbitrary) operation count, so
they rank causes within this corpus only. The mean column gives every
workload equal weight.

The first tables cover the nine development workloads only. The retrospective
holdouts, golife itself and two public programs follow in sections of their own: most are profiled
through a test binary, so their figures never enter a mean or a pooled column.
"""
import glob, json, os, sys
from collections import defaultdict

RETROSPECTIVE = ["jsonparse", "mutablecache"]
REAL = ["golife"]
PUBLIC = ["gofmt", "callgraph"]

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
everything = rows
rows = [r for r in everything if r[0] not in RETROSPECTIVE + REAL + PUBLIC]


def pct(n, total):
    return "%.1f%%" % (100.0 * n / total) if total else "n/a"


def mean(parts):
    return "%.1f%%" % (sum(100.0 * n / t for n, t in parts if t) / len(parts)) if parts else "n/a"


def prim(rc, cls):
    for c in rc["primary"]:
        if c["class"] == cls:
            return c["weight"]["bytes"]
    return 0


def prim_sites(rc, cls):
    for c in rc["primary"]:
        if c["class"] == cls:
            return c["weight"]["sites"]
    return 0


def weight(rc, key):
    return rc.get(key, {}).get("bytes", 0)


def cls_sum(rows_, names):
    return sum(c["weight"]["bytes"] for c in rows_ if c["class"] in names)


# A region has a recognised shape but no established bound, and a stack guess
# is about placement, so neither is an inferred lifetime.
LIFETIME = ["reusable_storage", "unique_owner_lifetime", "transferred_ownership",
            "bounded_borrow_lifetime", "conditional_lifetime"]
UNDERSTOOD = ["independently_model_checked", "static_unconditional", "static_conditional", "static_incomplete"]
# Written to exercise Alloy's own transformations. A mean over these and the
# rest would say nothing about ordinary programs.
BUILT_FOR_REUSE = {"reusebuf", "typedreuse"}
SPLIT = [("ordinary", [r for r in rows if r[0] not in BUILT_FOR_REUSE]),
         ("built for reuse", [r for r in rows if r[0] in BUILT_FOR_REUSE])]

metrics = ["Baseline allocated bytes", "Known allocation identity", "Class known, identity ambiguous", "Ownership understood", "Lifetime inferred",
           "Candidate retirement (unconditional)", "Candidate retirement (contract-dependent)", "Independently evaluated", "Contract-dependent", "Runtime-assisted opportunity",
           "Region shape, bound not shown", "Unresolved", "Implicit operations", "Unmatched", "Lifetime withheld (inside the rows above)"]


def matrix(rows):
    print("| Metric | " + " | ".join(w for w, _, _ in rows) + " |")
    print("|---|" + "---|" * len(rows))
    table = defaultdict(list)
    for w, rep, rc in rows:
        b = rc["baseline"]["bytes"]
        understood = cls_sum(rc["evidence"], UNDERSTOOD)
        shared = weight(rc, "ambiguous_class_known")
        vals = {
            "Baseline allocated bytes": "%d" % b,
            "Known allocation identity": pct(b - prim(rc, "unmatched_allocation") - shared, b),
            "Class known, identity ambiguous": pct(shared, b),
            "Region shape, bound not shown": pct(prim(rc, "region_lifetime"), b),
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
            "Lifetime withheld (inside the rows above)": pct(weight(rc, "lifetime_withheld"), b) if "lifetime_withheld" in rc else "n/a",
        }
        for m in metrics:
            table[m].append(vals[m])
    for m in metrics:
        print("| %s | %s |" % (m, " | ".join(table[m])))


def share_table(title, group, parts):
    """One row per name, one column per workload, rows without bytes left out."""
    names = sorted({n for w, _, _ in group for n in parts[w]}, key=lambda n: -sum(parts[w].get(n, 0) / rc["baseline"]["bytes"] for w, _, rc in group))
    print("\n| %s | %s |" % (title, " | ".join(w for w, _, _ in group)))
    print("|---|" + "---|" * len(group))
    for n in names:
        if any(parts[w].get(n) for w, _, _ in group):
            print("| %s | %s |" % (n, " | ".join(pct(parts[w].get(n, 0), rc["baseline"]["bytes"]) for w, _, rc in group)))


def separate(title, note, names):
    group = [r for r in everything if r[0] in names]
    if not group:
        return
    print("\n## %s\n" % title)
    print(note + "\n")
    matrix(group)
    share_table("Primary class", group, {w: {c["class"]: c["weight"]["bytes"] for c in rc["primary"]} for w, _, rc in group})
    share_table("Primary blocker", group, {w: {c["class"]: c["weight"]["bytes"] for c in rc["primary_blockers"]} for w, _, rc in group})
    print("\n| Workload | Heap sites | With an inferred lifetime | Guessed on the stack | Strategy A | Strategy B | Strategy C | Strategy C+ | Strategy E |")
    print("|---|---|---|---|---|---|---|---|---|")
    for w, _, rc in group:
        guess, s = prim_sites(rc, "stack_eligible"), {x["id"]: x for x in rc["strategies"]}
        print("| %s | %d | %d | %d | %s | %s |" % (w, rc["baseline"]["sites"] - guess, sum(prim_sites(rc, c) for c in LIFETIME), guess,
              " | ".join(pct(s[i]["weight"]["bytes"], rc["baseline"]["bytes"]) for i in ("A", "B", "C", "C+")),
              "qualifies" if s["E"]["applicable"] else "does not qualify"))
    origins = [(w, os.path.join(d, "..", w + ".origin.json")) for w, _, _ in group]
    origins = [(w, json.load(open(p))) for w, p in origins if os.path.exists(p)]
    if origins:
        print("\nWhere the bytes were allocated, by entry point of the program. The rest is the testing package, the test itself and the start of the process.\n")
        print("| Workload | Under | Share of the profile |")
        print("|---|---|---|")
        for w, o in origins:
            for k, v in o.items():
                if k != "total":
                    print("| %s | %s | %s |" % (w, k, pct(v, o["total"])))
            print("| %s | the rest | %s |" % (w, pct(o["total"] - sum(v for k, v in o.items() if k != "total"), o["total"])))


def others():
    separate("Retrospective holdouts: not independent evidence",
             "Holdout v1, unmodified. An analysis rule was once changed until jsonparse passed (bench/HOLDOUT.md), so this says nothing about programs Alloy has not seen. "
             "The profile is the test binary's: the stock mode, the hand-reuse mode twice, the fixture and the testing package together. It is not comparable with a stock run above, and there are no runtime totals or collector figures.",
             RETROSPECTIVE)
    separate("A program of useful size: golife",
             "golife analysing one small package of this repository, profiled through a benchmark in its test binary. The scope is the program's own code, cmd/golife and internal/, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.",
             REAL)
    separate("Public programs written by others: gofmt and callgraph",
             "Unmodified. gofmt from the Go toolchain formats package net/http, profiled through its own test TestAll with one goroutine. callgraph from golang.org/x/tools analyses bench/cliparse. The scope is the command's own package, and under top5 also the five packages that allocate most. There are no runtime totals or collector figures.",
             PUBLIC)


if not rows:
    print("# Deterministic reclamation feasibility: programs outside the development set")
    others()
    sys.exit()

print("# Deterministic reclamation feasibility: development workloads\n")
print("Analysis only. Bytes are from an exact (rate 1) allocation profile of one stock run (seed 1).")
print("Shares are of the baseline: every profiled heap byte, including implicit operations and unmatched samples.\n")

matrix(rows)
print("\n## Ordinary workloads and those built for reuse\n")
print("Mean of the workloads' shares, with the lowest and highest. Built for reuse: %s.\n" % ", ".join(sorted(BUILT_FOR_REUSE)))
print("| Share of baseline bytes | " + " | ".join("%s (%d)" % (n, len(g)) for n, g in SPLIT) + " |")
print("|---|" + "---|" * len(SPLIT))


def spread(group, f):
    parts = [(f(rc), rc["baseline"]["bytes"]) for _, _, rc in group]
    if not parts:
        return "n/a"
    shares = [100.0 * n / t if t else 0 for n, t in parts]
    return "%s (%.1f%% to %.1f%%)" % (mean(parts), min(shares), max(shares))


for name, f in [
        ("Unconditional lifetime", lambda rc: weight(rc, "candidate_retirement_unconditional")),
        ("Contract-dependent lifetime", lambda rc: weight(rc, "candidate_retirement_conditional")),
        ("Independently evaluated", lambda rc: weight(rc, "independently_evaluated")),
        ("Runtime-assisted opportunity", lambda rc: prim(rc, "runtime_bookkeeping_required")),
        ("Unresolved", lambda rc: prim(rc, "unresolved_lifetime")),
        ("Implicit operations", lambda rc: prim(rc, "implicit_allocation")),
        ("Unmatched", lambda rc: prim(rc, "unmatched_allocation"))]:
    print("| %s | %s |" % (name, " | ".join(spread(g, f) for _, g in SPLIT)))

print("\n## Sites\n")
print("Static sites, not bytes. Heap sites leave out the ones only guessed to be on the stack. A region is not counted as an inferred lifetime.\n")
print("| Workload | Heap sites | With an inferred lifetime | Bytes those carry | Region shape | Guessed on the stack | Stack, by the compiler | Eliminated |")
print("|---|---|---|---|---|---|---|---|")
for w, _, rc in rows:
    guess = prim_sites(rc, "stack_eligible")
    heap = rc["baseline"]["sites"] - guess
    n = sum(prim_sites(rc, c) for c in LIFETIME)
    out = {c["class"]: c["weight"]["sites"] for c in rc.get("outside_heap_classes") or []}
    print("| %s | %d | %d (%s) | %s | %d | %d | %s | %s |" % (
        w, heap, n, pct(n, heap), pct(sum(prim(rc, c) for c in LIFETIME), rc["baseline"]["bytes"]), prim_sites(rc, "region_lifetime"), guess,
        out.get("compiler_stack_placed", "n/a"), out.get("allocation_eliminated", "n/a")))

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
    for x in rc.get("ambiguous_lines") or []:
        # The site is unknown, but every candidate has the same one blocker.
        # A line with one candidate left is already counted at its site.
        if len(x["candidates"] or []) > 1 and x.get("class") in ("unresolved_lifetime", "runtime_bookkeeping_required"):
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

print("\n## Pointer density (share of baseline bytes)\n")
print("Whether the allocated type can hold pointers, for sites whose type is known. It says nothing about how many of an object's words are pointers: a heap profile does not record that.\n")
print("| Workload | Pointer-free | Pointer-containing | Type unknown or runtime |")
print("|---|---|---|---|")
for w, _, rc in rows:
    b = rc["baseline"]["bytes"]
    free = cls_sum(rc["gc_classes"], ["short_lived_pointer_free", "long_or_unknown_lived_pointer_free"])
    ptr = cls_sum(rc["gc_classes"], ["short_lived_pointer_containing", "long_or_unknown_lived_pointer_containing"])
    print("| %s | %s | %s | %s |" % (w, pct(free, b), pct(ptr, b), pct(b - free - ptr, b)))

others()

runs = [(w, os.path.join(d, "..", w + ".run.json")) for w, _, _ in rows]
runs = [(w, json.load(open(p))) for w, p in runs if os.path.exists(p)]
if runs:
    print("\n## Collector cost in one ordinary run (descriptive, not a benchmark)\n")
    print("Default GC settings, no profiling, one process on a shared machine. Rates are over the wall time of the operation loop.")
    print("Scannable is the pointer-bearing heap, stack and global space at the last collection: what one cycle walks.")
    print("Heap at end is what was allocated and not yet swept when the loop ended, dead objects included. No collection is forced, so it is not the live heap and not the heap after drain.\n")
    print("| Workload | Allocated | Objects | Allocation rate | GC cycles | Cycles per second | GC CPU share | Scannable | Heap at end | Peak RSS |")
    print("|---|---|---|---|---|---|---|---|---|---|")
    for w, r in runs:
        wall = r["wall_sec"]
        # Runs recorded before the field existed have no usable figure.
        scan = "%.2f MB" % (r["scannable_bytes"] / 1e6) if "scannable_bytes" in r else "not recorded"
        print("| %s | %.1f MB | %d | %s | %d | %s | %.1f%% | %s | %.2f MB | %.1f MB |" % (
            w, r["alloc_bytes_total"] / 1e6, r["alloc_objects_total"], "%.0f MB/s" % (r["alloc_bytes_total"] / 1e6 / wall) if wall else "n/a",
            r["gc_cycles"], "%.0f" % (r["gc_cycles"] / wall) if wall else "n/a",
            100.0 * r["gc_cpu_sec"] / r["cpu_sec"] if r["cpu_sec"] else 0,
            scan, r["live_heap_bytes"] / 1e6, r["peak_rss_kb"] / 1e3))
    print("\nNot measured: how long objects live, the live heap, and the heap after drain.")
