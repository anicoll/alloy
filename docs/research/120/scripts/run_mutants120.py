#!/usr/bin/env python3
"""Run the issue #120 mutants (mutants120.py) in a throwaway worktree.

usage: run_mutants120.py --scratch DIR --out DIR [--only M35,M36] [--audit] [--rerun]

The first run is BASE, the unmutated tree through every stage. If a stage
fails there, no kill in it means anything, so the driver stops.

--scratch is a detached `git worktree add --detach DIR <rev>` of the revision
under test. It must be clean at the start: a leftover change would be tested in
place of the revision, or with every mutant. The driver restores it after every
mutant, also when it is interrupted (SIGINT, SIGTERM or SIGHUP), and never
commits it. After a SIGKILL the next run refuses the tree until it is restored
by hand. GOLIFE_BIN and every ALLOY_* variable are dropped from the inherited
environment: a set GOLIFE_BIN would have difftest judge that binary instead of
the mutant. --audit takes the mutants from docs/audit/scripts/mutants.py (the
#92 catalogue) instead.

A rerun of the same command goes on where the last one stopped: a mutant is
skipped if --out holds its finished result (killed, survived or invalid) for
the same revision, toolchain, driver and mutant definition. A timeout is not
finished. --rerun runs the selected mutants regardless. A clean BASE is reused
on the same terms, also with --rerun; delete BASE.json to repeat it.

A signal that is ignored when the driver starts stays ignored, so a run under
nohup outlives its terminal.

Per mutant the driver records, in --out/<ID>.json, the
stages in the order they ran. It stops at the first that fails:

  applied    the replacement matched exactly once
  compiles   `go build ./...` succeeded (otherwise the mutant is invalid)
  stage1     `go test -failfast` on the catalogue's packages
  probes     internal/audit/research120: the pinned hypotheses and the guards
             of earlier survivors
  difftest   internal/audit/difftest with a golife built from the mutant:
             the flag profiles at 8 seeds each, strict, the fixed shapes and
             the seeded faults
  stage2     every other package except cmd/golife
  stage3     cmd/golife, in three shards as CI runs it
  verdict    killed (and by which stage) or SURVIVED

A stage that times out is recorded as a timeout, not as a kill. The first
failing test name is kept as evidence.
"""
import argparse, hashlib, importlib.util, json, os, re, signal, subprocess, sys, time

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))

FAIL = re.compile(r"^\s*--- FAIL: (\S+)", re.M)
PKGFAIL = re.compile(r"^FAIL\s+(\S+)", re.M)


def load(path):
    spec = importlib.util.spec_from_file_location("catalogue", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.MUTANTS


INHERITED = {k: v for k, v in os.environ.items() if k != "GOLIFE_BIN" and not k.startswith("ALLOY_")}


def kill_session(p):
    """Kill all a stage started. Tests give their children process groups of
    their own, so only the session reaches them all."""
    try:
        os.killpg(p.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    p.wait()
    for _ in range(20):
        if subprocess.run(["pkill", "-KILL", "-s", str(p.pid)]).returncode != 0:
            break
        time.sleep(0.1)


def sh(cmd, cwd, env=None, timeout=5400):
    t0 = time.time()
    p = subprocess.Popen(cmd, shell=True, cwd=cwd, env=dict(INHERITED, **(env or {})), stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, start_new_session=True)
    try:
        out, _ = p.communicate(timeout=timeout)
        return p.returncode, out, time.time() - t0
    except subprocess.TimeoutExpired:
        kill_session(p)
        out, _ = p.communicate()
        return 124, out + "\nTIMEOUT", time.time() - t0
    except BaseException:
        kill_session(p)
        raise


SIGNALS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)


def save(path, r):
    """Write a result whole or not at all: a rerun trusts what it finds."""
    with open(path + ".tmp", "w") as f:
        json.dump(r, f, indent=1)
    os.replace(path + ".tmp", path)


def finished(path, key):
    """Return the verdict of an earlier finished result with this key, or ""."""
    try:
        r = json.load(open(path))
    except (OSError, ValueError):
        return ""
    verdict = str(r.get("verdict", ""))
    done = verdict in ("clean", "SURVIVED") or verdict.startswith(("killed", "invalid"))
    return verdict if done and all(r.get(k) == v for k, v in key.items()) else ""


def interrupted(num, frame):
    raise SystemExit("interrupted by " + signal.Signals(num).name)


def changes(scratch):
    """List what differs from the revision, build leftovers included."""
    rc, out, _ = sh("git status --porcelain", scratch)
    if rc:
        sys.exit("%s is not a git worktree: %s" % (scratch, out.strip()))
    return out.strip()


def restore(scratch):
    """Undo the mutant and whatever its tests left. A signal waits until then."""
    signal.pthread_sigmask(signal.SIG_BLOCK, SIGNALS)
    try:
        rc, out, _ = sh("git checkout -- . && git clean -fdq", scratch)
        left = changes(scratch)
        if rc or left:
            sys.exit("cannot restore %s: %s %s" % (scratch, out.strip(), left))
    finally:
        signal.pthread_sigmask(signal.SIG_UNBLOCK, SIGNALS)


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
    ap.add_argument("--rerun", action="store_true")
    a = ap.parse_args()
    for s in SIGNALS:
        if signal.getsignal(s) != signal.SIG_IGN:
            signal.signal(s, interrupted)
    left = changes(a.scratch)
    if left:
        sys.exit("%s is not clean, so it is not the revision under test:\n%s" % (a.scratch, left))
    if os.path.realpath(a.scratch) == os.path.realpath(os.path.join(HERE, "..", "..", "..", "..")):
        sys.exit("--scratch is the checkout this driver runs from; give it a worktree of its own")
    os.makedirs(a.out, exist_ok=True)
    only = set(x for x in a.only.split(",") if x)
    path = os.path.join(HERE, "..", "..", "..", "audit", "scripts", "mutants.py") if a.audit else os.path.join(HERE, "mutants120.py")
    mutants = [m for m in load(path) if not only or m["id"] in only]
    base = os.path.join(a.out, "BASE.json")
    # A clean BASE holds for this revision, toolchain and driver only.
    key = {"revision": sh("git rev-parse HEAD", a.scratch)[1].strip(), "toolchain": sh("go version", a.scratch)[1].strip(),
           "driver": hashlib.sha256(open(os.path.abspath(__file__), "rb").read()).hexdigest()}
    if finished(base, key) != "clean":
        r = dict(key, id="BASE", verdict="clean")
        # stage1 is the union of the catalogue's packages.
        union = " ".join(sorted({p for m in mutants for p in (m.get("stage1") or m["tests"]).split()}))
        try:
            for name, cmd, env in stages({"stage1": union}, a.scratch):
                rc, out, dt = sh(cmd, a.scratch, env)
                r[name] = dict(rc=rc, seconds=round(dt), first_failure=failing(out) if rc else "")
                if rc:
                    r["verdict"] = "fails unmutated in " + name
                    break
        finally:
            restore(a.scratch)
        save(base, r)
        print("BASE", r["verdict"], flush=True)
        if r["verdict"] != "clean":
            sys.exit(1)
    for m in mutants:
        result = os.path.join(a.out, m["id"] + ".json")
        mkey = dict(key, mutant=hashlib.sha256(json.dumps(m, sort_keys=True).encode()).hexdigest())
        verdict = "" if a.rerun else finished(result, mkey)
        if verdict:
            print(m["id"], verdict, "(earlier result)", flush=True)
            continue
        r = dict({k: m[k] for k in ("id", "area", "class", "cls", "file", "desc") if k in m}, **mkey)
        target = os.path.join(a.scratch, m["file"])
        src = open(target).read()
        n = src.count(m["old"])
        r["applied"] = n == 1
        if n != 1:
            r["verdict"] = "invalid: replacement matches %d places" % n
        else:
            try:
                with open(target, "w") as f:
                    f.write(src.replace(m["old"], m["new"]))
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
                restore(a.scratch)
        save(result, r)
        print(m["id"], r.get("verdict"), flush=True)


if __name__ == "__main__":
    main()
