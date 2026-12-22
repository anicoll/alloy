#!/usr/bin/env python3
"""Tables for a flag-profile campaign (campaign.sh output, or .jsonl files).

usage: summarise_flags.py [--first SEED --seeds N --families K] DIR_OR_JSONL...

With a range, every family must hold exactly those seeds. The exit status is 1
when a program is missing, was not judged, or diverged.

Every denominator is kept. Only the "transformed" column is evidence about a
rewrite: a declined program ran stock Go only. "Retained storage rewritten"
counts programs that rewrote the very storage a body statement keeps, where a
wrong decision would show; the others test a neighbouring site or a harmless
body.
"""
import argparse, glob, json, os, sys
from collections import Counter, defaultdict

ap = argparse.ArgumentParser()
ap.add_argument("--first", type=int)
ap.add_argument("--seeds", type=int)
ap.add_argument("--families", type=int)
ap.add_argument("paths", nargs="+")
args = ap.parse_args()
rows, seen = [], set()
for a in args.paths:
    for p in sorted(glob.glob(os.path.join(a, "*.jsonl"))) if os.path.isdir(a) else [a]:
        for line in open(p):
            r = json.loads(line)
            if (r["profile"], r["seed"]) in seen:
                sys.exit("duplicate %s seed %d in %s" % (r["profile"], r["seed"], p))
            seen.add((r["profile"], r["seed"]))
            rows.append(r)
if not rows:
    sys.exit("no rows")
by, order = defaultdict(list), []
for r in rows:
    if r["profile"] not in by:
        order.append(r["profile"])
    by[r["profile"]].append(r)
pref = ["bytes", "typed", "typedslices", "growth", "slots", "regions", "generics", "methodvalues", "reflection", "combined"]
order.sort(key=lambda p: pref.index(p) if p in pref else 99)
print("| Family | Generated | Distinct | Compiled | Transformed | Retained storage rewritten | Declined | No site | Harness errors | Discrepancies | Rewritten sites by strategy |")
print("|---|---|---|---|---|---|---|---|---|---|---|")


def line(name, rs):
    o = Counter(r["outcome"] for r in rs)
    st = Counter()
    for r in rs:
        st.update(r.get("strategies") or {})
    # A discrepancy ran a rewritten program too.
    tr = [r for r in rs if r["outcome"] in ("transformed", "discrepancy")]
    print("| %s | %d | %d | %d | %d (%.0f%%) | %d | %d | %d | %d | %d | %s |" % (
        name, len(rs), len({r["program_sha256"] for r in rs}), sum(r["compiled"] for r in rs), len(tr), 100.0 * len(tr) / len(rs),
        sum(1 for r in tr if r.get("retained_rewritten")), o["declined"], o["no_site"], o["error"], o["discrepancy"],
        ", ".join("%s %d" % kv for kv in sorted(st.items())) or "none"))


for p in order:
    line(p, by[p])
line("**total**", rows)
bad = [r for r in rows if r["outcome"] in ("error", "discrepancy")]
if bad:
    print("\n## Errors and discrepancies\n")
    for r in bad:
        print("- %s seed %d: %s" % (r["profile"], r["seed"], r.get("err") or "stock %r, rewritten %r" % (r.get("stock"), r.get("rewritten"))))
problems = len(bad)
if args.seeds:
    want = set(range(args.first, args.first + args.seeds))
    if len(by) != args.families:
        problems += 1
        print("\nINCOMPLETE: %d of %d families" % (len(by), args.families))
    for p in order:
        got = {r["seed"] for r in by[p]}
        if got != want:
            problems += 1
            print("\nINCOMPLETE: %s lacks %d seeds and has %d outside the range" % (p, len(want - got), len(got - want)))
sys.exit(1 if problems else 0)
