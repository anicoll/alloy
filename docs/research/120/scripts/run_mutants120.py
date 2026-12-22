#!/usr/bin/env python3
"""Run the issue #120 mutants (mutants120.py) in a throwaway worktree.

usage: run_mutants120.py --scratch DIR --out DIR [--only M35,M36] [--audit]

The first run is BASE, the unmutated tree through every stage. If a stage
fails there, no kill in it means anything, so the driver stops.

--scratch is a detached `git worktree add --detach DIR <rev>` of the revision
under test; it is reset with `git checkout -- .` after every mutant and never
committed. --audit takes the mutants from docs/audit/scripts/mutants.py (the
#92 catalogue) instead. Per mutant the driver records, in --out/<ID>.json, the
stages in the order they ran. It stops at the first that fails:

  applied    the replacement matched exactly once
  compiles   `go build ./...` succeeded (otherwise the mutant is invalid)
  stage1     `go test -failfast` on the catalogue's packages
  probes     internal/audit/research120: the pinned hypotheses and the guards
             of earlier survivors
  difftest   internal/audit/difftest with a golife built from the mutant:
             the flag profiles at 8 seeds each, strict, and the seeded faults
  stage2     every other package except cmd/golife
  stage3     cmd/golife, in three shards as CI runs it
  verdict    killed (and by which stage) or SURVIVED

A stage that times out is recorded as a timeout, not as a kill. The first
failing test name is kept as evidence.
"""
import argparse, importlib.util, json, os, re, subprocess, sys, time

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))

FAIL = re.compile(r"^\s*--- FAIL: (\S+)", re.M)
PKGFAIL = re.compile(r"^FAIL\s+(\S+)", re.M)


def load(path):
    spec = importlib.util.spec_from_file_location("catalogue", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.MUTANTS


def sh(cmd, cwd, env=None, timeout=5400):
    e = dict(os.environ, **(env or {}))
    t0 = time.time()
    p = subprocess.Popen(cmd, shell=True, cwd=cwd, env=e, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, start_new_session=True)
    try:
        out, _ = p.communicate(timeout=timeout)
        return p.returncode, out, time.time() - t0
    except subprocess.TimeoutExpired:
        os.killpg(p.pid, 9)
        out, _ = p.communicate()
        return 124, out + "\nTIMEOUT", time.time() - t0


def failing(out):
    names = FAIL.findall(out)
    if names:
        return max(names, key=lambda n: n.count("/"))
    m = PKGFAIL.search(out)
    if m:
        return "package " + m.group(1)
    return out.strip().splitlines()[-1][:200] if out.strip() else "?"


def stages(m, scratch):
    packages = m.get("stage1") or m["tests"]
    stage1 = packages.split()
    yield "stage1", "go test -count=1 -failfast -timeout 60m " + packages, None
    yield "probes", "go test -count=1 -failfast -timeout 30m ./internal/audit/research120", None
    yield "difftest", "go test -count=1 -timeout 60m -run 'TestFlagProfiles$|TestSeededFaults' ./internal/audit/difftest", {
        "ALLOY_DIFFTEST_FLAG_N": "8", "ALLOY_DIFFTEST_STRICT": "1", "ALLOY_DIFFTEST_PAR": "4"}
    _, pk, _ = sh("go list ./...", scratch)
    pkgs = []
    for p in pk.split():
        rel = "./" + p.split("github.com/anicoll/alloy/", 1)[-1]
        if not p.startswith("github.com/anicoll/alloy/") or rel in ("./cmd/golife", "./internal/audit/research120", "./internal/audit/difftest"):
            continue
        if rel in stage1 or any(s.endswith("/...") and rel.startswith(s[:-4]) for s in stage1):
            continue
        pkgs.append(rel)
    yield "stage2", "go test -count=1 -failfast -timeout 80m " + " ".join(pkgs), None
    shard = ("go test -c -o golife.mutant.test ./cmd/golife && names=$(cd cmd/golife && ../../golife.mutant.test -test.list . | grep -E '^(Test|Fuzz|Example)');"
             " pids=; for i in 0 1 2; do run=$(echo \"$names\" | awk -v i=$i 'NR % 3 == i' | paste -sd'|');"
             " (cd cmd/golife && ../../golife.mutant.test -test.failfast -test.timeout 60m -test.run \"^($run)\\$\") & pids=\"$pids $!\"; done;"
             " rc=0; for p in $pids; do wait $p || rc=1; done; rm -f golife.mutant.test; exit $rc")
    yield "stage3", shard, None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scratch", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--only", default="")
    ap.add_argument("--audit", action="store_true")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(x for x in a.only.split(",") if x)
    path = os.path.join(HERE, "..", "..", "..", "audit", "scripts", "mutants.py") if a.audit else os.path.join(HERE, "mutants120.py")
    mutants = [m for m in load(path) if not only or m["id"] in only]
    base = os.path.join(a.out, "BASE.json")
    _, rev, _ = sh("git rev-parse HEAD", a.scratch)
    if not (os.path.exists(base) and json.load(open(base)).get("revision") == rev.strip() and json.load(open(base))["verdict"] == "clean"):
        r = {"id": "BASE", "revision": rev.strip(), "verdict": "clean"}
        # stage1 is the union of the catalogue's packages.
        union = " ".join(sorted({p for m in mutants for p in (m.get("stage1") or m["tests"]).split()}))
        for name, cmd, env in stages({"stage1": union}, a.scratch):
            rc, out, dt = sh(cmd, a.scratch, env)
            r[name] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
            if rc:
                r["verdict"] = "fails unmutated in " + name
                break
        json.dump(r, open(base, "w"), indent=1)
        print("BASE", r["verdict"], flush=True)
        if r["verdict"] != "clean":
            sys.exit(1)
    for m in mutants:
        r = {k: m[k] for k in ("id", "area", "class", "cls", "file", "desc") if k in m}
        target = os.path.join(a.scratch, m["file"])
        src = open(target).read()
        n = src.count(m["old"])
        r["applied"] = n == 1
        if n != 1:
            r["verdict"] = "invalid: replacement matches %d places" % n
        else:
            with open(target, "w") as f:
                f.write(src.replace(m["old"], m["new"]))
            try:
                rc, out, _ = sh("go build ./...", a.scratch)
                r["compiles"] = rc == 0
                if rc != 0:
                    r["verdict"] = "invalid: does not compile"
                    r["evidence"] = out[-500:]
                else:
                    r["verdict"] = "SURVIVED"
                    for name, cmd, env in stages(m, a.scratch):
                        rc, out, dt = sh(cmd, a.scratch, env)
                        r[name] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                        if rc == 124 or (rc != 0 and "panic: test timed out" in out):
                            r["verdict"] = "timeout in " + name
                            break
                        if rc != 0:
                            r["verdict"] = "killed (%s)" % name
                            break
            finally:
                sh("git checkout -- .", a.scratch)
        json.dump(r, open(os.path.join(a.out, m["id"] + ".json"), "w"), indent=1)
        print(m["id"], r.get("verdict"), flush=True)


if __name__ == "__main__":
    main()
