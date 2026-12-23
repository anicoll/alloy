#!/usr/bin/env python3
"""run.py GOLIFE SEED0 NFILES NFUNCS WORKDIR [flagset ...]  - generate, rewrite, compare.
flagsets: letters g t r (growth typed regions), f = stack filter on, 0 = none. Default: gtr.
Differences are appended to WORKDIR/diffs.jsonl; totals are printed as JSON."""
import json, os, re, subprocess, sys, shutil, collections
from concurrent.futures import ThreadPoolExecutor
GEN = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'gen.py')
golife, s0, nf, nfn, work = os.path.abspath(sys.argv[1]), int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4]), os.path.abspath(sys.argv[5])
sets = sys.argv[6:] or ['gtr']
J = int(os.environ.get('J', '2'))
FAST = os.environ.get('NOFORCE')
env = dict(os.environ, GOFLAGS='-p=1 -mod=mod', GOMAXPROCS='2', GOWORK='off')


def run(cmd, d, t=600):
    p = subprocess.run(cmd, cwd=d, env=env, capture_output=True, text=True, timeout=t)
    return p.returncode, p.stdout, p.stderr


def execute(d, exe, extra=()):
    c, o, e = run(['go', 'build', *extra, '-gcflags=-l -N' if False else '-gcflags=', '-o', exe, '.'], d)
    if c:
        return None, e[:1500]
    c, o, e = run([exe], d, 60)
    os.unlink(exe)
    return {l.split(' ', 1)[0]: l for l in o.splitlines()}, e[:500] if c else ''


def flags(fs):
    a = [] if 'f' in fs else ['-stack-filter=false']
    return a + [x for k, x in (('g', '-growth'), ('t', '-typed'), ('r', '-regions')) if k in fs]


def one(seed):
    st = collections.Counter(); d = f'{work}/p{seed}'
    diffs = []
    subprocess.run([sys.executable, GEN, str(seed), str(nfn), d], check=True)
    kinds = json.load(open(d + '/kinds.json'))
    base, err = execute(d + '/orig', d + '/o.exe')
    if base is None or err:
        return st, [dict(seed=seed, error='orig: ' + err)]
    forced = {}
    if not FAST:
        forced, err = execute(d + '/forced', d + '/f.exe')
        if forced is None:
            return st, [dict(seed=seed, error='forced: ' + err)]
    for f, k in kinds.items():
        st['funcs ' + k] += 1
        st['panic ' + k] += base.get(f[1:], 'P').endswith('P')
        st['wrong_if_reused ' + k] += not FAST and forced.get(f[1:]) != base.get(f[1:])
    for fs in sets:
        ov = f'{d}/ov-{fs}'
        try:
            c, o, e = run([golife, 'reuse', '-format', 'json', '-out', ov, *flags(fs), '.'], d + '/orig', int(os.environ.get('GT', '300')))
        except subprocess.TimeoutExpired:
            diffs.append(dict(seed=seed, flags=fs, error='golife: TIMEOUT')); continue
        try:
            rep = json.loads(o)
        except ValueError:
            diffs.append(dict(seed=seed, flags=fs, error='golife: ' + e[:800])); continue
        if rep.get('compiled') not in ('ok', 'not_run'):
            diffs.append(dict(seed=seed, flags=fs, error='compile: ' + str(rep.get('compile_error'))[:800]))
        tr = collections.defaultdict(set)
        for s in rep['sites']:
            f = s['function']
            if f not in kinds:
                continue
            k = s.get('kind') or 'bytes'
            k = 'typed' if k.startswith('typed') else 'growth' if k == 'growth' else 'regions' if s.get('region') or kinds[f] == 'regions' else 'bytes'
            if k == 'typed' and kinds[f] != 'typed':
                k += '*'
            elif s['var'] not in ('b0', 'b1', 'b2', 'g', 'r', 'kr'):
                k += '*'
            st[f'{fs} sites {k}'] += 1
            if s['transformed']:
                st[f'{fs} rewritten {k}'] += 1
                tr[f].add(s['var'] + ':' + k)
                if s.get('region'): st[f'{fs} slab'] += 1
                if s.get('retained_fields'): st[f'{fs} keptfield'] += 1
        for f in tr:
            if not any('*' not in x for x in tr[f]): continue
            st[f'{fs} rewritten&wrong_if_reused {kinds[f]}'] += not FAST and forced.get(f[1:]) != base.get(f[1:])
        if not rep.get('overlay'):
            continue
        ovf = rep['overlay'] if os.path.isabs(rep['overlay']) else f'{ov}/overlay.json'
        if not os.path.exists(ovf):
            ovf = subprocess.run(['find', ov, '-name', '*.json'], capture_output=True, text=True).stdout.split()[0]
        got, err = execute(d + '/orig', f'{d}/r-{fs}.exe', ['-overlay=' + ovf])
        if got is None or err:
            diffs.append(dict(seed=seed, flags=fs, error='run: ' + err)); continue
        for f in kinds:
            if got.get(f[1:]) != base.get(f[1:]):
                diffs.append(dict(seed=seed, flags=fs, func=f, kind=kinds[f], tr=sorted(tr[f])))
    if not diffs and not os.environ.get('KEEP'):
        shutil.rmtree(d)
    return st, diffs


os.makedirs(work, exist_ok=True)
tot, nd = collections.Counter(), 0
with ThreadPoolExecutor(J) as ex, open(work + '/diffs.jsonl', 'a') as out:
    for st, ds in ex.map(one, range(s0, s0 + nf)):
        tot += st; tot['files'] += 1
        json.dump(tot, open(work + '/totals.json', 'w'))
        for x in ds:
            nd += 1; out.write(json.dumps(x) + '\n'); out.flush()
print(json.dumps(dict(sorted(tot.items())), indent=0)); print('DIFFS', nd)
