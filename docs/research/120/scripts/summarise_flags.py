#!/usr/bin/env python3
"""Tables for a flag-profile campaign (campaign.sh output, or .jsonl files).

usage: summarise_flags.py DIR_OR_JSONL...

Every denominator is kept. Only the "transformed" column is evidence about a
rewrite: a declined program ran stock Go only.
"""
import glob, json, os, sys
from collections import Counter, defaultdict

rows, seen = [], set()
for a in sys.argv[1:]:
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
print("| Family | Generated | Distinct | Compiled | Transformed | with a retaining statement | Declined | No site | Harness errors | Discrepancies | Rewritten sites by strategy |")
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
        sum(1 for r in tr if r["retaining_statements"]), o["declined"], o["no_site"], o["error"], o["discrepancy"],
        ", ".join("%s %d" % kv for kv in sorted(st.items())) or "none"))


for p in order:
    line(p, by[p])
line("**total**", rows)
bad = [r for r in rows if r["outcome"] in ("error", "discrepancy")]
if bad:
    print("\n## Errors and discrepancies\n")
    for r in bad:
        print("- %s seed %d: %s" % (r["profile"], r["seed"], r.get("err") or "stock %r, rewritten %r" % (r.get("stock"), r.get("rewritten"))))
