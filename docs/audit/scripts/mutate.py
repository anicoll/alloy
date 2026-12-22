#!/usr/bin/env python3
"""Mutation study driver for issue #92 section 10.

usage: mutate.py --audit-tree DIR --scratch DIR --corpus DIR --baseline FILE --out DIR [--only M01,M02]

 --audit-tree  the audit worktree (holds internal/audit/difftest; never modified)
 --scratch     a throwaway checkout of the pinned revision (git worktree add --detach);
               mutants are applied here and reverted with `git checkout -- .`
 --corpus      stored difftest corpus (dir of NAME/main.go + stock.txt)
 --baseline    jsonl produced by TestReplayCorpus against the UNMUTATED golife
 --out         results directory (one JSON file per mutant)

Per mutant it records: applied/compiles; existing test suite (stage 1:
the packages named in the catalogue, -failfast); difftest replay (new unsafe
programs vs baseline and signature changes); the model checker (programs whose
model_check violations or per-site verification changed); native verification
on programs whose decisions changed. Nothing here is ever committed.
"""
import argparse, json, os, re, subprocess, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mutants import MUTANTS


def sh(cmd, cwd, env=None, timeout=None):
    e = dict(os.environ)
    if env:
        e.update(env)
    try:
        p = subprocess.run(cmd, shell=True, cwd=cwd, env=e, capture_output=True, text=True, timeout=timeout)
        return p.returncode, p.stdout + p.stderr
    except subprocess.TimeoutExpired as ex:
        return 124, "TIMEOUT " + str(ex)


def load_rows(path):
    rows = {}
    if os.path.exists(path):
        for l in open(path):
            l = l.strip()
            if l:
                r = json.loads(l)
                rows[r["name"]] = r
    return rows


def native_violations(binary, scratch, progdir, timeout=180):
    rc, out = sh("%s run -shadow=native -exec -plan=analyser -dir %s ." % (binary, progdir), scratch, timeout=timeout)
    return out.count("ALLOY LIFETIME VIOLATION:"), out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--audit-tree", dest="audit_tree", required=True)
    ap.add_argument("--scratch", required=True)
    ap.add_argument("--corpus", required=True)
    ap.add_argument("--baseline", required=True)
    ap.add_argument("--baseline-bin", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--only", default="")
    ap.add_argument("--par", default="3")
    ap.add_argument("--native-programs", type=int, default=3)
    ap.add_argument("--skip-full", action="store_true", help="do not run the slow cmd/golife suite for survivors")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(x for x in a.only.split(",") if x)
    base = load_rows(a.baseline)
    for m in MUTANTS:
        if only and m["id"] not in only:
            continue
        res = dict(id=m["id"], cls=m["cls"], file=m["file"], desc=m["desc"])
        t0 = time.time()
        sh("git checkout -- .", a.scratch)
        path = os.path.join(a.scratch, m["file"])
        src = open(path).read()
        if src.count(m["old"]) != 1:
            res["status"] = "ERROR: pattern occurs %d times" % src.count(m["old"])
            json.dump(res, open(os.path.join(a.out, m["id"] + ".json"), "w"), indent=1)
            continue
        open(path, "w").write(src.replace(m["old"], m["new"]))
        binary = os.path.join(a.out, "golife-" + m["id"])
        rc, out = sh("go build -o %s ./cmd/golife" % binary, a.scratch)
        if rc != 0:
            res["status"] = "invalid (does not compile)"
            res["detail"] = out[-400:]
            json.dump(res, open(os.path.join(a.out, m["id"] + ".json"), "w"), indent=1)
            sh("git checkout -- .", a.scratch)
            continue
        # Stage 1: existing tests, targeted packages, fail fast.
        rc, out = sh("go test -count=1 -failfast -timeout 25m %s" % m["tests"], a.scratch, timeout=1800)
        res["tests_stage1"] = "killed" if rc != 0 else "survived"
        if rc != 0:
            fails = re.findall(r"--- FAIL: (\S+)", out)
            res["tests_stage1_by"] = fails[:3] or [out.strip().splitlines()[-1][:160]]
        # Stage 2: the integration suites (cmd/golife native/differential/reuse tests and
        # the planner packages) for stage-1 survivors. A final full `go test ./...` for the
        # remaining survivors is run separately (see mutation-testing.md).
        if rc == 0 and not a.skip_full:
            rc2, out2 = sh("go test -count=1 -failfast -timeout 40m ./cmd/golife ./internal/reclaim ./internal/region ./internal/coverage ./internal/reuse ./pkg/... 2>&1 | grep -v 'no test files'", a.scratch, timeout=3000)
            fails = re.findall(r"--- FAIL: (\S+)", out2)
            res["tests_full"] = "killed" if (fails or "FAIL" in out2) else "survived"
            if fails:
                res["tests_full_by"] = fails[:3]
        else:
            res["tests_full"] = "n/a (killed in stage 1)" if rc != 0 else "skipped"
        # difftest replay on the stored corpus.
        outf = os.path.join(a.out, m["id"] + ".replay.jsonl")
        env = dict(GOLIFE_BIN=binary, ALLOY_DIFFTEST_CORPUS=a.corpus, ALLOY_DIFFTEST_BASELINE=a.baseline,
                   ALLOY_DIFFTEST_REPLAY_OUT=outf, ALLOY_DIFFTEST_PAR=a.par)
        sh("go test ./internal/audit/difftest -run TestReplayCorpus -count=1 -timeout 60m", a.audit_tree, env=env, timeout=3600)
        rows = load_rows(outf)
        newunsafe = [n for n, r in rows.items() if r.get("mismatch") and not base.get(n, {}).get("mismatch")]
        changed = [n for n, r in rows.items() if base.get(n) and r.get("sig") != base[n].get("sig")]
        modelchg = [n for n in changed if rows[n].get("model_violations") != base[n].get("model_violations")]
        res["replay_programs"] = len(rows)
        res["decision_changed"] = len(changed)
        res["difftest_new_unsafe"] = len(newunsafe)
        res["difftest_new_unsafe_programs"] = newunsafe[:6]
        res["difftest"] = "killed" if newunsafe else ("observable-but-undetected" if changed else "no-effect-on-corpus")
        res["model_violation_changes"] = len(modelchg)
        # Native verification of programs whose decisions changed (candidates only).
        nat = []
        for n in changed:
            if rows[n].get("candidates", 0) > base[n].get("candidates", 0) or n in newunsafe:
                nat.append(n)
        res["native_checked"] = []
        killed_native = False
        for n in nat[: a.native_programs]:
            d = os.path.join(a.corpus, n)
            vm, _ = native_violations(binary, a.scratch, d)
            vb, _ = native_violations(a.baseline_bin, a.scratch, d)
            res["native_checked"].append(dict(program=n, mutant_violations=vm, baseline_violations=vb))
            if vm > vb:
                killed_native = True
        res["native"] = "killed" if killed_native else ("not-detected" if res["native_checked"] else "no candidate-changing program")
        if m["file"].startswith("internal/reuse"):
            env = dict(GOLIFE_BIN=binary, ALLOY_DIFFTEST_LOOP_N="40", ALLOY_DIFFTEST_SEED="1", ALLOY_DIFFTEST_PAR=a.par,
                       ALLOY_DIFFTEST_LOOP_OUT=os.path.join(a.out, m["id"] + ".loop.jsonl"))
            rcl, outl = sh("go test ./internal/audit/difftest -run TestLoopReuseSmoke -count=1 -v -timeout 60m", a.audit_tree, env=env, timeout=3600)
            mm = re.search(r"diverged=(\d+)", outl)
            res["loop_diverged"] = int(mm.group(1)) if mm else None
            res["difftest_loop"] = "killed" if res["loop_diverged"] else "survived"
        res["seconds"] = round(time.time() - t0)
        res["status"] = "ok"
        json.dump(res, open(os.path.join(a.out, m["id"] + ".json"), "w"), indent=1)
        sh("git checkout -- .", a.scratch)
        print(m["id"], res["tests_stage1"], res.get("tests_full"), res["difftest"], res["native"], flush=True)


if __name__ == "__main__":
    main()
