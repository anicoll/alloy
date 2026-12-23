#!/usr/bin/env python3
"""reduce.py GOLIFE PROGDIR K OUTDIR [golife flags]: extract function K and delete lines and blocks while the
rewritten program still prints something else than the original."""
import os, re, subprocess, sys, shutil, json
g, prog, k, out = os.path.abspath(sys.argv[1]), sys.argv[2], int(sys.argv[3]), os.path.abspath(sys.argv[4])
fl = sys.argv[5:] or ['-growth', '-typed', '-regions', '-stack-filter=false']
here = os.path.dirname(os.path.abspath(__file__))
subprocess.run([sys.executable, here + '/extract.py', prog, str(k), out], check=True)
env = dict(os.environ, GOFLAGS='-p=1 -mod=mod', GOMAXPROCS='2')
W = out + '/.w'; os.makedirs(W, exist_ok=True); shutil.copy(out + '/go.mod', W)


def run(c, t=60):
    try:
        p = subprocess.run(c, cwd=W, env=env, capture_output=True, text=True, timeout=t)
        return p.returncode, p.stdout
    except subprocess.TimeoutExpired:
        return 99, ''


def bad(lines):
    open(W + '/main.go', 'w').write('\n'.join(lines))
    if run(['go', 'build', '-o', 'a.exe', '.'])[0]:
        return False
    c, a = run(['./a.exe'], 10)
    if c or a.strip().endswith('P'):
        return False
    shutil.rmtree(W + '/ov', ignore_errors=True)
    run([g, 'reuse', '-out', 'ov', *fl, '.'])
    if not os.path.exists(W + '/ov/overlay.json') or run(['go', 'build', '-overlay=ov/overlay.json', '-o', 'b.exe', '.'])[0]:
        return False
    c, b = run(['./b.exe'], 10)
    return a != b


L = [l for l in open(out + '/main.go').read().split('\n') if l.strip()]
if not bad(L):
    print('not reproduced alone'); sys.exit(1)
changed = True
while changed:
    changed = False
    i = len(L) - 1
    while i >= 0:
        if i < len(L) and i < next((j for j, l in enumerate(L) if re.match(r'func (\([^)]*\) )?f%d(h\d)?\(' % k, l)), 0) and (L[i][0] in '\t )}' or os.environ.get('KEEPLIB')):
            i -= 1; continue  # library: whole declarations only
        if i >= len(L):
            i = len(L) - 1
        cands = [L[:i] + L[i + 1:]]
        if L[i].rstrip().endswith('{'):  # block: drop it, or only its frame
            ind = len(L[i]) - len(L[i].lstrip()); j = i + 1
            while j < len(L) and not (len(L[j]) - len(L[j].lstrip()) == ind and L[j].strip()[0] in '})'):
                j += 1
            if j < len(L):
                cands = [L[:i] + L[j + 1:]] + ([L[:i] + L[i + 1:j] + L[j + 1:]] if ind else [])
        m = re.match(r'(\s*)if .*? \{ (.*) \}$', L[i])
        if m:
            cands.append(L[:i] + [m[1] + m[2]] + L[i + 1:])
        for c in cands:
            if bad(c):
                L = c; changed = True; break
        i -= 1
open(out + '/main.go', 'w').write('\n'.join(L) + '\n')
subprocess.run(['gofmt', '-w', out + '/main.go'])
shutil.rmtree(W)
print(len(L), 'lines')
