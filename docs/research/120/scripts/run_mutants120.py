#!/usr/bin/env python3
"""Run the issue #120 mutants (mutants120.py) in a throwaway worktree.

usage: run_mutants120.py --scratch DIR --out DIR [--only M35,M36]

--scratch is a detached `git worktree add --detach DIR <rev>` of the revision
under test; it is reset with `git checkout -- .` after every mutant and never
committed. Per mutant the driver records, in --out/<ID>.json:

  applied    the replacement matched exactly once
  compiles   `go build ./...` succeeded (otherwise the mutant is invalid)
  stage1     `go test -failfast` on the catalogue's packages
  stage2     only for stage-1 survivors: every other package except
             cmd/golife, which includes internal/audit/difftest (a golife
             built from the mutant, run differentially on the flag profiles
             and the seeded faults)
  difftest   only for survivors: TestFlagProfiles with 10 seeds per profile
  stage3     only for survivors: `go test ./cmd/golife`
  verdict    killed (and by which stage) or survived

The first failing test name is kept as evidence.
"""
import argparse, json, os, re, subprocess, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mutants120 import MUTANTS


def sh(cmd, cwd, env=None, timeout=None):
    e = dict(os.environ)
    if env:
        e.update(env)
    t0 = time.time()
    try:
        p = subprocess.run(cmd, shell=True, cwd=cwd, env=e, capture_output=True, text=True, timeout=timeout)
        return p.returncode, p.stdout + p.stderr, time.time() - t0
    except subprocess.TimeoutExpired as ex:
        return 124, "TIMEOUT " + str(ex), time.time() - t0


FAIL = re.compile(r"^\s*--- FAIL: (\S+)", re.M)
PKGFAIL = re.compile(r"^FAIL\s+(\S+)", re.M)


def failing(out):
    m = FAIL.search(out)
    if m:
        return m.group(1)
    m = PKGFAIL.search(out)
    return ("package " + m.group(1)) if m else out.strip().splitlines()[-1][:200] if out.strip() else "?"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scratch", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--only", default="")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(x for x in a.only.split(",") if x)
    for m in MUTANTS:
        if only and m["id"] not in only:
            continue
        r = dict(id=m["id"], area=m["area"], file=m["file"], desc=m["desc"])
        path = os.path.join(a.scratch, m["file"])
        src = open(path).read()
        n = src.count(m["old"])
        r["applied"] = n == 1
        if n != 1:
            r["verdict"] = "invalid: replacement matches %d places" % n
        else:
            open(path, "w").write(src.replace(m["old"], m["new"]))
            rc, out, _ = sh("go build ./...", a.scratch, timeout=900)
            r["compiles"] = rc == 0
            if rc != 0:
                r["verdict"] = "invalid: does not compile"
                r["evidence"] = out[-500:]
            else:
                rc, out, dt = sh("go test -count=1 -failfast -timeout 60m " + m["stage1"], a.scratch, timeout=3900)
                r["stage1"] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                if rc != 0:
                    r["verdict"] = "killed (stage 1)"
                else:
                    stage1 = set(m["stage1"].split())
                    rc, pk, _ = sh("go list ./...", a.scratch)
                    pkgs = []
                    for p in pk.split():
                        rel = "./" + p.split("github.com/anicoll/alloy/", 1)[-1] if "github.com/anicoll/alloy/" in p else "."
                        if rel.endswith("/cmd/golife") or rel in stage1 or any(s.endswith("/...") and rel.startswith(s[:-4]) for s in stage1):
                            continue
                        pkgs.append(rel)
                    rc, out, dt = sh("go test -count=1 -failfast -timeout 80m " + " ".join(pkgs), a.scratch, timeout=5400)
                    r["stage2"] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                    if rc != 0:
                        r["verdict"] = "killed (stage 2)"
                    else:
                        rc, out, dt = sh("go test -count=1 -timeout 60m -run 'TestFlagProfiles$' ./internal/audit/difftest", a.scratch,
                                         env={"ALLOY_DIFFTEST_FLAG_N": "10", "ALLOY_DIFFTEST_STRICT": "1", "ALLOY_DIFFTEST_PAR": "4"}, timeout=3600)
                        r["difftest"] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                        if rc != 0:
                            r["verdict"] = "killed (flag-profile difftest)"
                        else:
                            rc, out, dt = sh("go test -count=1 -failfast -timeout 60m ./cmd/golife", a.scratch, timeout=4000)
                            r["stage3"] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                            r["verdict"] = "killed (stage 3, cmd/golife)" if rc else "SURVIVED"
            sh("git checkout -- .", a.scratch)
        json.dump(r, open(os.path.join(a.out, m["id"] + ".json"), "w"), indent=1)
        print(m["id"], r.get("verdict"), flush=True)


if __name__ == "__main__":
    main()
