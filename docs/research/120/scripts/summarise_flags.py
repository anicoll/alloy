#!/usr/bin/env python3
"""Tables and checks for flag-profile rows (campaign.sh output, or .jsonl files).

usage: summarise_flags.py [RANGE] DIR_OR_JSONL...
       summarise_flags.py RANGE --exit-status N CHUNK
RANGE: --first SEED --seeds N --families bytes,typed,...

The first form prints the tables and exits 1 when they do not support a claim:
- a program was not judged, or diverged. A divergence is a difference in output
  or a timeout, a rewritten program killed at the time limit. The two are
  counted apart, and both fail;
- a line does not parse, or a row contradicts itself;
- a family has no program rewritten by its own strategy (OWN), or, in a range
  of 100 seeds or more, `combined` or `combinedslots` lacks one of its
  strategies or `generics` a rewrite of the storage its feature acts on. A smaller range prints a note;
- with RANGE, the rows are not exactly those seeds of those families;
- in a campaign directory, a chunk differs from what its .status file sealed
  (the test's exit status and the chunk's SHA-256), or that exit status is not
  explained by the chunk's rows;
- in a campaign directory, an attempt that was set aside (<seed>.errors-<n>)
  holds a divergence, or the log of an interrupted one (<seed>.unfinished-<n>)
  does.

A chunk with harness errors and no divergence is set aside and retried by the
next run, see campaign.sh. Until an attempt is without errors, the tables count
the rows of the last one, so its errors fail the campaign. "Retried chunks"
lists every attempt that was set aside, with its errors, and every interrupted
one that had logged an error (<seed>.unfinished-<n>.partial).

The second form checks one chunk as campaign.sh finishes it: rows complete and
consistent, exit status explained. It exits 1 when they are not, 3 when the
chunk holds errors and no divergence, and 0 otherwise. A divergence fails the
campaign at the end. The control on strategies is not applied to
a chunk either. It is a property of the range: a few seeds in a row may all
hold retaining bodies, which a sound transformer declines.

The families with -slots (OFF) test a strategy that golife switches off by
default. They run it with ALLOY_UNSAFE_SLOTS=1, which is for verification only.
Their table, total, notes and problems stand apart under their own heading, and
the totals of the enabled strategies never include them. A problem there fails
the campaign too: it is reported apart, not excused.

Every denominator is kept. "Transformed" counts any rewrite; "own strategy"
counts the programs that say something about the family. A declined program ran
stock Go only. "Feature storage" and "retained storage" count programs that
rewrote the storage the family's feature acts on in the loop, or the very
storage a body statement keeps, where a wrong decision would show.
"""
import argparse, glob, hashlib, json, os, re, sys
from collections import Counter, defaultdict

LARGE = 100
# The rewrites each family is there to exercise, as familyRewrites in
# internal/audit/difftest/genflags_test.go. A new family must be added here.
OWN = {
    "bytes": ["buffer"], "typed": ["typed_record"], "typedslices": ["typed_slice"], "growth": ["growth"], "slots": ["slot"],
    "regions": ["region"], "generics": ["buffer", "typed_record"], "methodvalues": ["buffer"], "reflection": ["buffer"],
    "combined": ["buffer", "growth", "region", "typed_record", "typed_slice"],
    "combinedslots": ["buffer", "growth", "region", "slot", "typed_record", "typed_slice"],
}
# The families of a strategy that is off by default.
OFF = ("slots", "combinedslots")
FEATURE = ("generics", "methodvalues", "reflection")


def rewritten(r):
    """The sites by strategy whose rewrite ran in a comparison."""
    return r.get("strategies") or {} if r["outcome"] in ("transformed", "discrepancy") else {}


def own(r):
    """Whether the family's own strategy rewrote the program: for combined any,
    for combinedslots the slot rewrite."""
    st = rewritten(r)
    return bool(st) if r["profile"] == "combined" else all(s in st for s in needed(r["profile"]))


def needed(p):
    return ["slot"] if p == "combinedslots" else OWN[p]


def contradiction(r):
    """Say how a row contradicts itself, or return ""."""
    if r["profile"] not in OWN:
        return "unknown family"
    if type(r["seed"]) is not int or not r["program_sha256"]:
        return "no seed or program hash"
    outcome = ("error" if r.get("err") else "discrepancy" if r["diverged"] else "transformed" if r["transformed"] > 0
               else "declined" if r["rejected"] > 0 else "no_site")
    if r["outcome"] != outcome:
        return "outcome %s, but the other fields say %s" % (r["outcome"], outcome)
    if sum((r.get("strategies") or {}).values()) != r["transformed"]:
        return "%d transformed sites, but strategies %s" % (r["transformed"], r.get("strategies"))
    off = r["profile"] in OFF
    if off != ("-slots" in (r.get("flags") or [])):
        return "-slots is set for a family of the enabled strategies, or missing from one that tests it"
    if not off and "slot" in (r.get("strategies") or {}):
        return "a slot rewrite in a family of the enabled strategies"
    if r.get("timeout") and not r["diverged"]:
        return "a timeout, but not a divergence"
    if not r["compiled"] and outcome != "error":
        return "not compiled, but no error"
    return ""


def read(path):
    """Return the usable rows of a file and the problems found in it."""
    rows, problems = [], []
    data = open(path, "rb").read()
    if data and not data.endswith(b"\n"):
        problems.append("%s: the last line is cut off" % path)
    for i, text in enumerate(data.splitlines(), 1):
        try:
            r = json.loads(text)
            why = contradiction(r)
        except (ValueError, KeyError, TypeError, AttributeError) as e:
            why = "unreadable row: %r" % e
        if why:
            problems.append("%s line %d: %s" % (path, i, why))
        else:
            rows.append(r)
    return rows, problems


def unexplained(rows, status):
    """A Go test exits 1 when it failed, and otherwise when it panicked, timed
    out or was killed. Only the first is explained by an error or divergence
    row, and each such row must cause it."""
    failed = sum(r["outcome"] in ("error", "discrepancy") for r in rows)
    if status == (1 if failed else 0):
        return []
    return ["the test's exit status was %d, with %d errors and divergences in its rows" % (status, failed)]


def sealed(path, rows):
    """Check a campaign chunk against its .status file."""
    try:
        status, digest = open(path[:-len(".jsonl")] + ".status").read().split()
        status = int(status)
    except (OSError, ValueError):
        return ["%s: no readable .status file, so the test's exit status is unknown" % path]
    if hashlib.sha256(open(path, "rb").read()).hexdigest() != digest:
        return ["%s changed after the campaign wrote it; delete it and rerun" % path]
    return ["%s: %s" % (path, why) for why in unexplained(rows, status)]


def bad(r):
    """Describe the row's error or divergence."""
    what = r.get("err") or ("TIMEOUT, " if r.get("timeout") else "") + "stock %r, rewritten %r" % (r.get("stock", ""), r.get("rewritten", ""))
    return "%s seed %d: %s" % (r["profile"], r["seed"], what)


def campaign(path):
    """Read a campaign directory. Return its rows, the problems and the retried
    chunks. A chunk no attempt has finished is represented by its last one."""
    rows, problems, retried = [], [], []
    attempts, chunks = defaultdict(dict), []
    for f in sorted(glob.glob(os.path.join(path, "*.jsonl"))):
        m = re.fullmatch(r"(\d+)\.errors-(\d+)\.jsonl", os.path.basename(f))
        if m:
            attempts[m[1]][int(m[2])] = f
        else:
            chunks.append(os.path.basename(f)[:-len(".jsonl")])
            rs, why = read(f)
            rows += rs
            problems += why + sealed(f, rs)
    for seed in sorted(attempts, key=int):
        for n in sorted(attempts[seed]):
            f = attempts[seed][n]
            rs, why = read(f)
            problems += why + sealed(f, rs)
            errors = [r for r in rs if r["outcome"] == "error"]
            diverged = [r for r in rs if r["diverged"]]
            if not errors:
                problems.append("%s holds no error, so nothing says why it was set aside" % f)
            problems += ["set aside in %s: %s" % (f, bad(r)) for r in diverged]
            last = seed not in chunks and n == max(attempts[seed])
            if last:
                rows += rs
            retried.append((seed, "chunk %s, attempt %d, %s: %d errors" % (seed, n, "NOT YET RETRIED" if last else "retried", len(errors)),
                            [bad(r) for r in errors]))
    # The rows of an attempt that ended early; the last line may be cut off.
    for f in sorted(glob.glob(os.path.join(path, "*.unfinished-*.partial"))):
        errors = [r for r in read(f)[0] if r["outcome"] == "error"]
        seed, n = re.fullmatch(r"(\d+)\.unfinished-(\d+)\.partial", os.path.basename(f)).groups()
        if errors:
            retried.append((seed, "chunk %s, interrupted attempt %s: %d errors before it ended" % (seed, n, len(errors)), [bad(r) for r in errors]))
    for f in sorted(glob.glob(os.path.join(path, "*.unfinished-*.log"))):
        problems += ["interrupted run %s: %s" % (f, text.strip()) for text in open(f, errors="replace") if "DIVERGENCE " in text]
    return rows, problems, retried


def coverage(rows, first, seeds, families):
    """Check that the rows are exactly the range's programs."""
    want, got = set(range(first, first + seeds)), defaultdict(set)
    for r in rows:
        got[r["profile"]].add(r["seed"])
    problems = ["INCOMPLETE: %s lacks %d seeds and has %d outside the range" % (p, len(want - got[p]), len(got[p] - want))
                for p in families if got[p] != want]
    return problems + ["UNEXPECTED family: " + p for p in sorted(set(got) - set(families))]


def controls(p, rs, seeds):
    """Return (problems, notes) about what the family's rows never rewrote."""
    count = Counter()
    for r in rs:
        count.update(rewritten(r).keys())
    problems, notes, large = [], [], []
    if not any(own(r) for r in rs):
        problems.append("%s: no program was rewritten by the family's own strategy (%s), so nothing was compared"
                        % (p, "any" if p == "combined" else " and ".join(needed(p))))
    if p in ("combined", "combinedslots"):
        large = [s for s in OWN[p] if not count[s]]
    if p in FEATURE and not any(rewritten(r) and r.get("feature_rewritten") for r in rs):
        if p == "generics":
            large.append("feature storage")
        else:
            notes.append("%s: no program rewrote the storage its feature acts on; the rewrites are beside the feature" % p)
    for s in large:
        if seeds >= LARGE:
            problems.append("%s: no program was rewritten by %s in %d seeds" % (p, s, seeds))
        else:
            notes.append("%s: no program was rewritten by %s; %d seeds are too few to require it" % (p, s, seeds))
    return problems, notes


def line(name, rs):
    o = Counter(r["outcome"] for r in rs)
    programs, sites = Counter(), Counter()
    for r in rs:
        programs.update(rewritten(r).keys())
        sites.update(rewritten(r))
    timeouts = sum(bool(r.get("timeout")) for r in rs)
    tr = [r for r in rs if rewritten(r)]
    featured = [r for r in rs if r["profile"] in FEATURE]
    cells = [name, len(rs), len({r["program_sha256"] for r in rs}), sum(r["compiled"] for r in rs),
             "%d (%.0f%%)" % (len(tr), 100.0 * len(tr) / len(rs)), sum(own(r) for r in rs),
             sum(1 for r in featured if rewritten(r) and r.get("feature_rewritten")) if featured else "-",
             sum(1 for r in tr if r.get("retained_rewritten")), o["declined"], o["no_site"], o["error"], o["discrepancy"] - timeouts, timeouts,
             ", ".join("%s %d (%d)" % (s, programs[s], sites[s]) for s in sorted(programs)) or "none"]
    print("| " + " | ".join(str(c) for c in cells) + " |")


def section(title, families, by, total):
    """Print the table of the families with rows and what is wrong with them.
    Return the problems."""
    rows = [r for p in families for r in by[p]]
    problems, notes = [], []
    print("## %s\n" % title)
    if not rows:
        print("No programs.\n")
        return []
    print("| Family | Generated | Distinct | Compiled | Transformed | Own strategy rewritten | Feature storage rewritten | Retained storage rewritten"
          " | Declined | No site | Harness errors | Output differences | Timeouts | Rewritten programs (sites) by strategy |")
    print("|" + "---|" * 14)
    for p in families:
        if by[p]:
            line(p, by[p])
            why, note = controls(p, by[p], len({r["seed"] for r in by[p]}))
            problems += why
            notes += note
    line("**%s**" % total, rows)
    problems += [bad(r) for r in rows if r["outcome"] in ("error", "discrepancy") and not r.get("timeout")]
    problems += [bad(r) for r in rows if r.get("timeout")]
    if notes:
        print("\nNotes:\n\n" + "\n".join("- " + n for n in notes))
    print("\nProblems:" + ("\n\n" + "\n".join("- " + p for p in problems) if problems else " none.") + "\n")
    return problems


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--first", type=int)
    ap.add_argument("--seeds", type=int)
    ap.add_argument("--families")
    ap.add_argument("--exit-status", type=int)
    ap.add_argument("paths", nargs="+")
    a = ap.parse_args()
    ranged = {a.first is not None, a.seeds is not None, a.families is not None}
    if len(ranged) > 1 or a.exit_status is not None and False in ranged:
        ap.error("--first, --seeds and --families go together, and --exit-status needs them")
    families = a.families.split(",") if a.families is not None else None
    if families and (set(families) - set(OWN) or len(set(families)) != len(families)):
        ap.error("--families names an unknown family, or one twice; known: " + ",".join(OWN))

    rows, problems, retried = [], [], []
    for path in a.paths:
        rs, why, again = campaign(path) if os.path.isdir(path) else read(path) + ([],)
        rows += rs
        problems += why
        retried += again
    twice = [k for k, n in Counter((r["profile"], r["seed"]) for r in rows).items() if n > 1]
    problems += ["DUPLICATE: %s seed %d" % k for k in twice]
    if families:
        problems += coverage(rows, a.first, a.seeds, families)

    if a.exit_status is not None:
        problems += unexplained(rows, a.exit_status)
    else:
        by = defaultdict(list)
        for r in rows:
            by[r["profile"]].append(r)
        general = list(problems)
        problems += section("Enabled strategies", [p for p in OWN if p not in OFF], by, "total, enabled strategies")
        problems += section("Slot reuse: switched off by default, verification only", OFF, by, "total, off by default")
        if not rows:
            general.append("no rows")
            problems.append("no rows")
        if retried:
            print("## Retried chunks\n\n%d attempts of %d chunks were set aside for harness errors.\n" % (len(retried), len({seed for seed, _, _ in retried})))
            for _, title, errors in retried:
                print("- " + title + "".join("\n  - " + e for e in errors))
        print("%s## Problems of the rows and files\n\n%s" % ("\n" if retried else "", "\n".join("- " + p for p in general) or "None."))
    for p in problems:
        print(p, file=sys.stderr)
    retry = a.exit_status is not None and any(r["outcome"] == "error" for r in rows) and not any(r["diverged"] for r in rows)
    sys.exit(1 if problems else 3 if retry else 0)


if __name__ == "__main__":
    main()
