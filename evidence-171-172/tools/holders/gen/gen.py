#!/usr/bin/env python3
"""Random ALIASING programs for golife reuse. gen.py SEED NFUNCS OUTDIR
Writes OUTDIR/orig/main.go, OUTDIR/forced/main.go (every site always reuses its
storage) and OUTDIR/kinds.json (function -> strategy)."""
import json, os, random, re, sys

B, Y, PB, PPB, S, PS, PPS, LS, LB, A, PA, MB, MS, LY, LPB, BX, PBX, BS, PBS, A4, L, PL, F, VS = (
    '[]byte', '*byte', '*[]byte', '**[]byte', 'S', '*S', '**S', '[]*S', '[][]byte', '[2][]byte', '*[2][]byte',
    'map[int][]byte', 'map[int]*S', '[]*byte', '[]*[]byte', 'Box[[]byte]', '*Box[[]byte]', 'Box[*S]', '*Box[*S]',
    '*[4]byte', 'L', '*L', 'func() []byte', '[]S')
PPPS = '***S'
PTR = {PPS: PPPS, B: PB, PB: PPB, S: PS, PS: PPS, A: PA, BX: PBX, BS: PBS, L: PL}
DEREF = {v: k for k, v in PTR.items()}
FIELDS = [('b', B), ('p', PB), ('next', PS), ('a', A), ('q', Y), ('l', LB), ('m', MB)]
SHORT = {PPPS: 'PPPS', B: 'B', Y: 'Y', PB: 'PB', PPB: 'PPB', S: 'S', PS: 'PS', PPS: 'PPS', LS: 'LS', LB: 'LB', A: 'A', PA: 'PA', MB: 'MB',
         MS: 'MS', LY: 'LY', LPB: 'LPB', BX: 'BX', PBX: 'PBX', BS: 'BS', PBS: 'PBS', A4: 'A4', L: 'L', PL: 'PL', F: 'F', VS: 'VS'}
ZERO = {S: 'S{}', A: '[2][]byte{}', BX: 'Box[[]byte]{}', BS: 'Box[*S]{}'}
WEIGHT = {B: 9, Y: 3, PB: 5, PPB: 3, S: 2, PS: 7, PPS: 3, LS: 3, LB: 4, A: 2, PA: 2, MB: 1, MS: 1, LY: 1, LPB: 2, BX: 1, PBX: 2,
          BS: 1, PBS: 1, A4: 1, VS: 1}

PURE = {B: 9, Y: 4, PB: 8, PPB: 6, PS: 5, PPS: 4, S: 1, A4: 1, PBX: 1, PA: 1}
LIB = open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'lib.go.txt')).read()
EXCL = set(filter(None, os.environ.get('EXCLUDE', '').split(',')))


REC = int(sys.argv[1]) % 8 == 0 and not os.environ.get("NOREC")  # recursive helpers in one file of eight: see README


RECUR = bool(os.environ.get("RECUR"))


class V:
    def __init__(s, name, ty, w=1, ro=False, outer=False):
        s.name, s.ty, s.w, s.ro, s.outer = name, ty, w, ro, outer


LEAF = {PPPS: 'ref(ref(mkS(%d)))', B: 'mkB(%d)', Y: '&mkB(%d)[0]', PB: 'ref(mkB(%d))', PPB: 'ref(ref(mkB(%d)))', S: '(*mkS(%d))', PS: 'mkS(%d)', PPS: 'ref(mkS(%d))',
        LS: '[]*S{mkS(%d), mkS(7)}', LB: '[][]byte{mkB(%d), mkB(8)}', A: '([2][]byte{mkB(%d), mkB(9)})', PA: '&[2][]byte{mkB(%d), mkB(9)}',
        MB: 'map[int][]byte{0: mkB(%d)}', MS: 'map[int]*S{0: mkS(%d)}', LY: '[]*byte{&mkB(%d)[0], &mkB(3)[1]}', LPB: '[]*[]byte{ref(mkB(%d)), ref(mkB(3))}',
        BX: '(Box[[]byte]{mkB(%d)})', PBX: '&Box[[]byte]{mkB(%d)}', BS: '(Box[*S]{mkS(%d)})', PBS: '&Box[*S]{mkS(%d)}', A4: '&[4]byte{%d, 2}',
        L: 'L{L{}, L{L{}}, make(L, %d%%5)}', PL: 'ref(L{L{L{}}, make(L, %d%%5)})', VS: '[]S{*mkS(%d), {}}'}


def zero(t):
    return ZERO.get(t, 'nil')


class Fn:
    """One tested function with its private helpers."""

    def __init__(s, r, k, kind):
        s.r, s.k, s.kind, s.n, s.helpers, s.out = r, k, kind, 0, [], []
        s.pout = r.choice([0.03, 0.15, 0.4, 0.8])  # chance to write an outer variable
        s.pcall = r.choice([0.3, 0.5, 0.7])
        s.glob = r.random() < 0.5
        s.lib = True
        s.inmain = False
        s.loopdepth = 0
        s.selfh = None
        s.hot = set()
        s.careful = r.random() < .8
        s.focus = s.careful and kind != 'growth' and r.random() < .8
        s.pure = False
        s.cold = False
        s.results = set()

    def ishot(s, x):
        return any(w in s.hot for w in re.findall(r'[a-z]\w*', x))

    def new(s, p='v'):
        s.n += 1
        return f'{p}{s.n}'

    def pick_ty(s):
        table = s.fam if s.pure else WEIGHT
        return s.r.choices(list(table), list(table.values()))[0]

    # ---- expressions: (text, type, guards, addressable)
    def steps(s, e):
        x, t, g, ad = e
        i = s.r.randrange(2)
        o = []
        nn = g if re.match(r'\(?&|ref\(|\(\*\[4\]byte|mk', x) and x.count('(') < 9 and not re.search(r'\[', x.split(')')[0][2:]) else g + [f'{x} != nil']
        if t == B:
            i = s.r.choice([0, 0, 1, 1, 2, 3])
            cut = bool(re.search(r':[^=]*\]$', x)) or x.count(':]') + x.count('[:') > 0
            o.append((f'&{x}[{0 if cut else i}]', Y, g + [f'len({x}) > {0 if cut else i}'], False))
            if not cut and s.r.random() < .5:
                o += [(f'{x}[{i}:]', B, g + [f'len({x}) > {i}'], False), (f'{x}[:{i+2}]', B, g + [f'len({x}) > {i+1}'], False)]
                if s.r.random() < .2:
                    o.append((f'{x}[:2:2]', B, g + [f'len({x}) > 1'], False))
            if not cut and (not (s.inmain and s.careful and s.ishot(x)) and s.r.random() < .5 or s.r.random() < .03):
                o.append((f'(*[4]byte)({x})', A4, g + [f'len({x}) >= 4'], False))
        elif t in DEREF:
            if not re.match(r'\(?&', x) or s.r.random() < .1:
                o.append((f'(*{x})', DEREF[t], nn, True))
            if s.r.random() < .3:
                o.append((f'deref({x})', DEREF[t], nn, False))
        if t in (S, PS):
            g2 = nn if t == PS else g
            a2 = ad or t == PS
            for f, ft in FIELDS:
                o.append((f'{x}.{f}', ft, g2, a2))
            if a2:
                o += [(f'{x}.x[:]', B, g2, False), (f'(&{x}.x)', A4, g2, False), (f'&{x}.x[{i}]', Y, g2, False)]
        elif t in (LS, LB, LPB, LY, L, VS):
            el = {LS: PS, LB: B, LPB: PB, LY: Y, L: L, VS: S}[t]
            o += [(f'{x}[{i}]', el, g + [f'len({x}) > {i}'], True)] * 2 + [(f'{x}[1:]', t, g + [f'len({x}) > 1'], False)]
        elif t == A:
            o.append((f'{x}[{i}]', B, g, ad))
            if ad:
                o.append((f'{x}[:]', LB, g, False))
        elif t == PA:
            o += [(f'{x}[{i}]', B, nn, True), (f'{x}[:]', LB, nn, False)]
        elif t == MB:
            o.append((f'{x}[0]', B, g, False))
        elif t == MS:
            o.append((f'{x}[0]', PS, g, False))
        elif t in (BX, BS):
            o.append((f'{x}.v', B if t == BX else PS, g, ad))
        elif t in (PBX, PBS):
            o += [(f'{x}.v', B if t == PBX else PS, nn, True), (f'{x}.Get()', B if t == PBX else PS, nn, False)]
        elif t == A4:
            o += [(f'{x}[:]', B, nn, False), (f'&{x}[{i}]', Y, nn, False)]
        if t in PTR:
            if ad and (not x.startswith('(*') or s.r.random() < .1):
                o += [(f'(&{x})', PTR[t], g, False)] * 2
            if s.r.random() < .25:
                o.append((f'ref({x})', PTR[t], g, False))
        if s.r.random() < .1:
            o.append((f'id({x})', t, g, False))
        if not s.lib:
            o = [q for q in o if not re.match(r'(ref|id|deref)\(', q[0])]
        if s.inmain and s.careful and s.ishot(x):
            o = [q for q in o if not q[0].startswith('ref(') and not (q[0].startswith('(&') and re.fullmatch(r'\(&(v\d+|b\d|e\d+)\)', q[0]))]
        return o

    def walk(s, sc, want, lv=False):
        """A path of steps from a variable to type want (None: any)."""
        for _ in range(14):
            c = [v for v in sc if not (lv and v.outer and s.r.random() >= s.pout)]
            if lv and s.pure and s.r.random() < .9:
                c = [v for v in c if v.name[0] in 'vr' or v.name[0] == 'g' and s.r.random() < .3]
            if not c:
                return None
            if s.cold:
                c = [v for v in c if v.name not in s.hot]
                if not c:
                    return None
            elif s.inmain and s.hot and s.r.random() < .7:
                c = [v for v in c if v.name in s.hot] or c
            v = s.r.choices(c, [v.w for v in c])[0]
            e = (v.name, v.ty, [], not v.ro)
            n = s.r.choice([0, 1, 1, 2, 2, 3, 4])
            for j in range(6):
                if (want is None or e[1] == want) and j >= n and (not lv or (e[3] and not (j == 0 and v.ro))):
                    return e
                o = s.steps(e)
                if want is not None:
                    hit = [q for q in o if q[1] == want]
                    if hit and s.r.random() < .5:
                        o = hit
                if not o:
                    break
                e = s.r.choice(o)
                if len(e[0]) > 60:
                    break
        return None

    def calls(s, t):
        return [(h, i) for h in s.helpers for i, rt in enumerate(h['res']) if rt == t and len(h['res']) == 1]

    def args(s, h, sc, d):
        for _ in range(4):
            q = s.args1(h, sc, d)
            if not s.inmain or s.ishot(q[0]):
                break
        return q

    def args1(s, h, sc, d):
        a, g = [], []
        for p in h['par']:
            e = s.expr(p, sc, d + 1)
            a.append(e[0]); g += e[2]
        if h['rec']:
            a.append('1' if h is not s.selfh else 'd-1')
            if h is s.selfh:
                g = ['d > 0'] + g
        if h['meth']:
            return f'{paren(a[0])}.{h["name"]}({", ".join(a[1:])})', g + ([f'{a[0]} != nil'] if h['par'][0] == PS else [])
        return f'{h["name"]}({", ".join(a)})', g

    def expr(s, t, sc, d=0):
        r = s.r.random()
        if d < 3 and r < s.pcall * .5:
            c = s.calls(t)
            if c:
                x, g = s.args(s.r.choice(c)[0], sc, d)
                return (x, t, g, False)
        if r < .9 or d > 2:
            e = s.walk(sc, t)
            if e:
                return e
        return s.cons(t, sc, d)

    def cons(s, t, sc, d):
        old = s.cold
        s.cold = s.cold or (s.inmain and s.careful)
        try:
            return s.cons1(t, sc, d)
        finally:
            s.cold = old

    def cons1(s, t, sc, d):
        r = s.r
        if s.pure and t in LEAF:
            u = DEREF.get(t)
            c = r.random()
            if u and c < .75:
                for _ in range(6):
                    e = s.walk(sc, u)
                    if e and (e[3] or s.lib):
                        break
                if e and e[3] and not s.lib:
                    return (f'&{e[0]}' if e[0][0] != '&' else f'(&{e[0]})', t, e[2], False)
                if e and s.lib:
                    return (f'(&{e[0]})', t, e[2], False) if e[3] and e[0][0] != '(' and c < .35 else (f'ref({e[0]})', t, e[2], False)
            if s.lib and c < .9:
                a, b = s.walk(sc, t), s.walk(sc, t)
                if a and b:
                    return (f'pick({s.cond(sc)}, {a[0]}, {b[0]})', t, a[2] + b[2], False)
            if s.focus and r.random() < .85:
                return (zero(t) if t in ZERO else f'({t})(nil)', t, [], False)
            x = LEAF[t] % r.randrange(200)
            return (f'({x})' if x[0] == '&' else x, t, [], False)
        k = r.randrange(200)
        sub = (lambda u: s.expr(u, sc, d + 1)) if d < 3 else (lambda u: (zero(u), u, [], False))
        if t in LEAF and r.random() < (.92 if d >= 3 else .4 if d else .3):
            x = LEAF[t] % k
            return (f'({x})' if x[0] == '&' else x, t, [], False)
        if d >= 3:
            return (zero(t) if t in ZERO or t == F else f'({t})(nil)', t, [], False)
        if t == B:
            c = r.random()
            if c < .35:
                return (f'[]byte{{{k}, {k//2}, 3, 4}}', t, [], False)
            a, b = sub(B), sub(B)
            if c < .55:
                return (f'append({a[0]}, {b[0]}...)', t, a[2] + b[2], False)
            if c < .7:
                return (f'append({a[0]}, {k})', t, a[2], False)
            if c < .8:
                return (f'append([]byte(nil), {a[0]}...)', t, a[2], False)
            if c < .9:
                return (f'pick({s.cond(sc)}, {a[0]}, {b[0]})', t, a[2] + b[2], False)
            p = sub(LB)
            return (f'first({p[0]})', t, p[2], False)
        if t == Y:
            a = sub(B)
            return (f'&{a[0]}[0]', t, a[2] + [f'len({a[0]}) > 0'], False) if 'append' not in a[0] else (f'&[]byte{{{k}}}[0]', t, [], False)
        if t in (S, PS):
            fs, g = [], []
            for f, ft in FIELDS:
                if r.random() < .25:
                    e = sub(ft)
                    fs.append(f'{f}: {e[0]}'); g += e[2]
            amp = '&' if t == PS else ''
            return (f'{amp}S{{{", ".join(["n: " + str(k)] + fs)}}}' if t == PS else f'(S{{{", ".join(["n: " + str(k)] + fs)}}})', t, g, False)
        if t in (LS, LB, LPB, LY, L, VS):
            el = {LS: PS, LB: B, LPB: PB, LY: Y, L: L, VS: S}[t]
            a, b = sub(el), sub(el)
            c = r.random()
            if c < .5:
                return (f'{t}{{{a[0]}, {b[0]}}}', t, a[2] + b[2], False)
            w = sub(t)
            if c < .8:
                return (f'append({w[0]}, {a[0]})', t, w[2] + a[2], False)
            w2 = sub(t)
            return (f'append({w[0]}, {w2[0]}...)', t, w[2] + w2[2], False)
        if t == A:
            a, b = sub(B), sub(B)
            return (f'([2][]byte{{{a[0]}, {b[0]}}})', t, a[2] + b[2], False)
        if t in (MB, MS):
            a = sub(B if t == MB else PS)
            return (f'{t}{{0: {a[0]}}}', t, a[2], False)
        if t in (BX, BS):
            a = sub(B if t == BX else PS)
            return (f'({t}{{{a[0]}}})', t, a[2], False)
        if t in DEREF:
            a = sub(DEREF[t])
            return (f'ref({a[0]})', t, a[2], False)
        if t == A4:
            return ('&[4]byte{1, 2}', t, [], False)
        return (zero(t), t, [], False)

    def cond(s, sc):
        r = s.r
        c = r.random()
        if c < .35:
            return f'I%{r.choice([2, 3])} == {r.randrange(2)}'
        if c < .7:
            return f'I == {r.randrange(4)}'
        e = s.walk(sc, B)
        if e and not e[2]:
            return f'len({e[0]}) > {r.randrange(6)}'
        return f'I > {r.randrange(4)}'

    # ---- statements
    def emit(s, ind, x):
        s.out.append('\t' * ind + x)
        if s.inmain:
            m = re.match(r'(?:var )?([^=]*?)(?: :=|=| = | := )(.*)$', x)
            if m and ' {' != x[-2:] and s.ishot(m[2]):
                for w in re.findall(r'(?<![.\w])[vo]\d+', m[1]):
                    s.hot.add(w)
            elif x.startswith('for _, e') and s.ishot(x.split('range', 1)[1]):
                s.hot.add(x.split()[2])
            elif re.match(r'f\d+h|set|copy|swap', x) and s.ishot(x):
                s.hot.update(re.findall(r'(?<![.\w])o\d+', x))

    def guarded(s, ind, g, x):
        if s.pure and s.r.random() < .35 and not x.startswith('return'):
            g = g + [paren2(s.cond([]) if s.r.random() < .8 else 'I >= 0')]
        if s.inmain and s.r.random() < (.12 if s.careful else .4):
            g = g + [s.r.choice(['I == 1', 'I == 2', 'I%2 == 0', 'I < 3'])]
        g = list(dict.fromkeys(g))
        if g and ('d > 0' in g or s.r.random() < .95):
            s.emit(ind, f'if {conj(g)} {{')
            s.emit(ind + 1, x)
            s.emit(ind, '}')
        else:
            s.emit(ind, x)

    def declare(s, ind, sc, t, e, w=2):
        v = s.new()
        if e[2]:
            s.emit(ind, f'var {v} {t}')
            s.guarded(ind, e[2], f'{v} = {e[0]}')
        else:
            s.emit(ind, f'var {v} {t} = {e[0]}' if s.r.random() < .3 or e[0] in ('nil',) else f'{v} := {e[0]}')
        s.emit(ind, f'_ = {v}')
        if s.pure and t in DEREF and t != A4 and s.r.random() < .55:  # merge with another address
            q = s.expr(t, sc) if s.r.random() < .4 else s.walk([x for x in sc if x.name[0] in 'pg'] or sc, t)
            if q and q[0] != v:
                c = conj([paren2(s.cond([]))] + q[2])
                if s.r.random() < .15:
                    s.emit(ind, f'for range 2 {{ if {v} != nil {{ *{v} = *{v} }}; if {c} {{ {v} = {q[0]} }} }}')
                else:
                    s.emit(ind, f'if {c} {{ {v} = {q[0]} }}')
        sc.append(V(v, t, w))

    def stmts(s, ind, sc, n, depth):
        sc = list(sc)
        for _ in range(n):
            s.stmt(ind, sc, depth)
        return sc

    def stmt(s, ind, sc, depth):
        r = s.r
        c = r.random()
        if s.pure:
            c = r.choice([.1, .1, .1, .1, .1, .4, .4, .4, .4, .4, .4, .55, .6, .6, .68, .85])
            if s.focus:
                c = r.choice([.1, .1, .1, .4, .4, .4, .55, .6, .6, .68, .72, .85])
            pv = [v for v in sc if v.name[0] in 'vr' and v.ty in DEREF and v.ty != A4]
            if pv and r.random() < .45:  # a store through a pointer variable
                v = r.choice(pv)
                lv = (f'(*{v.name})', DEREF[v.ty], [f'{v.name} != nil'], True)
                if lv[1] in (PB, PS) and r.random() < .3 and lv[1] in DEREF and lv[1] != PS:
                    lv = (f'(*{lv[0]})', DEREF[lv[1]], lv[2] + [f'{lv[0]} != nil'], True)
                e = s.walk(sc, lv[1])
                if e and e[0] != lv[0]:
                    return s.guarded(ind, lv[2] + e[2], f'{lv[0]} = {e[0]}')
        if s.inmain and s.careful:
            c = r.choice([.1, .1, .1, .4, .55, .6, .6, .68, .72, .76, .83, .85, .85, .93, .95])
        if s.helpers and r.random() < s.pcall * (.75 if s.inmain else .35):
            h = r.choice(s.helpers)
            x, g = s.args(h, sc, 0)
            if h is s.selfh and r.random() < .3:
                return
            if not h['res']:
                return s.guarded(ind, g, x)
            tg = []
            for t in h['res']:
                q = r.random()
                lv = s.walk(sc, t, True) if q < (.12 if s.careful else .4) else None
                if lv:
                    g += lv[2]; tg.append(lv[0])
                elif q > .93:
                    tg.append('_')
                else:
                    v = s.new(); s.emit(ind, f'var {v} {t}'); s.emit(ind, f'_ = {v}'); s.results.add(v)
                    tg.append(v); sc.append(V(v, t, 3))
            return s.guarded(ind, g, f'{", ".join(tg)} = {x}')
        if s.inmain and not s.careful and r.random() < s.pout * .5:
            vs = [v for v in sc if v.outer and v.ty != F]
            for _ in range(6):
                v = r.choice(vs)
                lv = (v.name, v.ty, [], True)
                for _ in range(r.choice([0, 0, 1, 1, 2])):
                    q = [y for y in s.steps(lv) if y[3]]
                    lv = r.choice(q) if q else lv
                e = s.expr(lv[1], sc)
                if s.ishot(e[0]) and not lv[0].startswith('(&'):
                    return s.guarded(ind, lv[2] + e[2], f'{lv[0]} = {e[0]}')
            return
        if s.inmain and not s.careful and r.random() < s.pout * .3:
            el = {LS: PS, LB: B, LPB: PB, LY: Y, L: L, VS: S}
            vs = [v for v in sc if v.outer and v.ty in el]
            if vs:
                v = r.choice(vs)
                e = s.expr(el[v.ty], sc)
                return s.guarded(ind, e[2], f'{v.name} = append({v.name}, {e[0]})')
        if c < .30:
            t = s.pick_ty()
            return s.declare(ind, sc, t, s.expr(t, sc))
        if c < .52:
            lv = s.walk(sc, None if r.random() < .5 else s.pick_ty(), True)
            if lv and lv[1] != F:
                old = s.cold
                s.cold = old or s.inmain and s.careful and not re.fullmatch(r'v\d+', lv[0])
                e = s.expr(lv[1], sc)
                s.cold = old
                if e[0] == lv[0]:
                    return
                if r.random() < .15:
                    pt = PTR.get(lv[1])
                    if pt:
                        return s.guarded(ind, lv[2] + e[2], f'set(&{lv[0]}, {e[0]})')
                return s.guarded(ind, lv[2] + e[2], f'{lv[0]} = {e[0]}')
            return
        if c < .58:
            t = s.pick_ty()
            a, b = s.walk(sc, t, True), s.walk(sc, t, True)
            if a and b and a[0] != b[0]:
                if r.random() < .3 and t in PTR:
                    return s.guarded(ind, a[2] + b[2], f'swap(&{a[0]}, &{b[0]})')
                e = s.expr(t, sc) if r.random() < .4 else a
                return s.guarded(ind, a[2] + b[2] + e[2], f'{a[0]}, {b[0]} = {b[0]}, {e[0]}')
            return
        if c < .66 and depth < 2:
            s.emit(ind, f'if {paren2(s.cond(sc))} {{')
            s.stmts(ind + 1, sc, r.randint(1, 2), depth + 1)
            if r.random() < .5:
                s.emit(ind, '} else {')
                s.stmts(ind + 1, sc, r.randint(1, 2), depth + 1)
            return s.emit(ind, '}')
        if c < .70 and depth < 2:
            j = s.new('j')
            s.emit(ind, f'for {j} := 0; {j} < 2; {j}++ {{')
            s.loopdepth += 1
            s.stmts(ind + 1, sc, r.randint(1, 3), depth + 1)
            if r.random() < .2:
                s.emit(ind + 1, f'if {paren2(s.cond(sc))} {{'); s.emit(ind + 2, r.choice(['break', 'continue'])); s.emit(ind + 1, '}')
                s.stmts(ind + 1, sc, 1, depth + 1)
            s.loopdepth -= 1
            return s.emit(ind, '}')
        if c < .75 and depth < 2:
            t = r.choice([LS, LB, LB, LPB, MB, LY, VS, PA])
            e = s.walk(sc, t)
            if e:
                el = {LS: PS, LB: B, LPB: PB, MB: B, LY: Y, VS: S, PA: B}[t]
                v = s.new('e'); body = list(sc) + [V(v, el, 4)]
                g = e[2] + ([f'{e[0]} != nil'] if t == PA else [])
                s.emit(ind, f'if {conj(g)} {{' if g else '{')
                s.emit(ind + 1, f'for _, {v} := range {paren2(e[0])} {{'); s.emit(ind + 2, f'_ = {v}')
                s.stmts(ind + 2, body, r.randint(1, 2), depth + 1)
                s.emit(ind + 1, '}')
                return s.emit(ind, '}')
            return
        if c < .78 and depth < 2:
            s.emit(ind, f'switch I % 3 {{')
            for q in range(2):
                s.emit(ind, f'case {q}:')
                s.stmts(ind + 1, sc, 1, depth + 1)
                if q == 0 and r.random() < .2:
                    s.emit(ind + 1, 'fallthrough')
            return s.emit(ind, '}')
        if c < .84:
            t = r.choice([LB, LS, LPB, LY, VS, B])
            a, b = s.walk(sc, t), s.walk(sc, t)
            if a and b:
                return s.guarded(ind, a[2] + b[2], f'copy({a[0]}, {b[0]})')
            return
        if c < .92:
            e = s.walk(sc, B)
            if e and r.random() < .7:
                return s.guarded(ind, e[2] + [f'len({e[0]}) > 1'], f'{e[0]}[1] = byte(I*3 + {r.randrange(50)})')
            e = s.walk(sc, Y)
            if e:
                return s.guarded(ind, e[2] + [f'{e[0]} != nil'], f'*{e[0]} = byte(I + {r.randrange(50)})')
            return
        if c < .94:
            e = s.walk(sc, r.choice([MB, MS]))
            if e:
                q = s.expr(B if e[1] == MB else PS, sc)
                return s.guarded(ind, e[2] + q[2] + [f'{e[0]} != nil'], f'{e[0]}[0] = {q[0]}')
            return
        if c < .96 and s.glob:
            t = r.choice([B, PS, PB])
            e = s.expr(t, sc)
            return s.guarded(ind, e[2], f'g{SHORT[t]} = {e[0]}')
        if c < .965:
            e = s.walk(sc, B)
            lv = [v for v in sc if v.ty == F]
            if e and lv:
                g = conj(e[2])
                return s.emit(ind, f'{lv[0].name} = func() []byte {{ ' + (f'if {g} {{ return {e[0]} }}; return nil' if g else f'return {e[0]}') + ' }')
            return
        if c < .975:
            s.emit(ind, 'func() {')
            s.stmts(ind + 1, sc, 1, 2)
            return s.emit(ind, '}()')

    def helper(s, i):
        r = s.r
        h = dict(name=f'f{s.k}h{i}', rec=REC and r.random() < .1)
        s.pure = s.careful and (s.focus or r.random() < .85)
        T = PS if s.kind == 'typed' and r.random() < .75 else B
        fam = {T: 8, PTR[T]: 7, PTR[PTR[T]]: 4}
        s.fam = fam if s.focus or r.random() < .8 else PURE
        fl, fw = list(fam), [5, 4, 2]
        s.lib = r.random() < (.05 if s.focus else .15 if s.pure else .6)
        base = {'typed': [PS, PS, B, PPS, LS, LB], 'bytes': [B, B, B, PB, LB, Y]}.get(s.kind, [B, B, B, PB, LB, Y])
        if s.careful and s.kind != 'typed':
            base = [B, B, B, Y, PB]
        first = B if s.careful and s.kind != 'typed' and r.random() < .8 else PS if s.careful and s.kind == 'typed' and r.random() < .7 else r.choice(base)
        h['par'] = [first] + [s.pick_ty() for _ in range(r.choice([0, 1, 1, 2]))]
        if s.pure:
            h['par'] = [first if first in (B, PS) else T] + r.choices(fl, fw, k=r.choice([0, 0, 1, 1, 2]))
        r.shuffle(h['par'])
        h['res'] = [r.choice(h['par']) if r.random() < .5 else (r.choice(base) if r.random() < .4 else s.pick_ty()) for _ in range(r.choice([0, 1, 1, 1, 1, 2] if not s.careful else [0, 1, 1, 1, 1, 1, 1, 2]))]
        if s.pure:
            h['res'] = r.choices(fl, fw, k=r.choice([0, 1, 1, 1, 1, 2]))
        h['meth'] = h['par'][0] in (S, PS) and r.random() < .5
        named = r.random() < .3 and h['res']
        ps = [f'p{j}' for j in range(len(h['par']))]
        dec = [f'{p} {t}' for p, t in zip(ps, h['par'])]
        if h['rec']:
            dec.append('d int')
        recv = ''
        if h['meth']:
            recv = f'({dec[0]}) '; dec = dec[1:]
        rs = ', '.join((f'r{j} {t}' if named else t) for j, t in enumerate(h['res']))
        mark = len(s.out)
        s.emit(0, f'func {recv}{h["name"]}({", ".join(dec)}) {"(" + rs + ") " if rs else ""}{{')
        sc = [V(p, t, 3) for p, t in zip(ps, h['par'])]
        if named:
            sc += [V(f'r{j}', t, 2) for j, t in enumerate(h['res'])]
        if s.glob:
            sc += [V('gB', B, 1), V('gPB', PB, 1), V('gPS', PS, 1)]
        if h['rec']:
            s.selfh = h; s.helpers.append(h)
            s.emit(1, '_ = d')
        n = r.choice([0, 1, 2, 2, 3, 4] if not s.pure else [1, 2, 3, 4, 5, 6])
        cut = r.randint(0, n)
        sc = s.stmts(1, sc, cut, 0)
        if r.random() < .25:
            s.emit(1, f'if {paren2(s.cond(sc))} {{')
            sc2 = s.stmts(2, sc, r.randint(0, 1), 1)
            s.ret(2, sc2, h, named)
            s.emit(1, '}')
        sc = s.stmts(1, sc, n - cut, 0)
        s.ret(1, sc, h, named)
        s.emit(0, '}')
        if h['rec']:
            s.selfh = None; s.helpers.remove(h)
        s.helpers.append(h)

    def ret(s, ind, sc, h, named):
        if not h['res']:
            return s.emit(ind, 'return')
        es = [s.expr(t, sc) for t in h['res']]
        g = list(dict.fromkeys(sum((e[2] for e in es), [])))
        if named and s.r.random() < .5:
            for j, e in enumerate(es):
                s.guarded(ind, e[2], f'r{j} = {e[0]}')
            return s.emit(ind, 'return')
        if g:
            s.emit(ind, f'if {conj(g)} {{')
        s.emit(ind + bool(g), 'return ' + ', '.join(e[0] for e in es))
        if g:
            s.emit(ind, '}')
            s.emit(ind, 'return ' + ', '.join(f'r{j}' if named else zero(t) for j, t in enumerate(h['res'])))

    def sites(s, sc):
        """[(orig, forced, hoist)] and the site variables."""
        r, out = s.r, []
        LEN = lambda: r.choice(['h.z', 'h.z', '4+I%3', 'h.z+I%4', '8'])
        fill = lambda v: r.choice([f'for j := range {v} {{ {v}[j] = byte(I*16 + j) }}', f'fill({v}, I)', f'{v}[0] = byte(I + 1)'])
        if s.kind in ('bytes', 'regions'):
            for q in range(1 if s.kind == 'bytes' else r.choice([2, 2, 3])):
                v, n = f'b{q}', LEN()
                out.append((f'{v} := make([]byte, {n})', f'{v} := remake(&k{v}, {n})', f'var k{v} []byte', fill(v)))
                sc.append(V(v, B, 7, ro=r.random() < .5))
        elif s.kind == 'growth':
            out.append(('var g []byte', 'g = g[:0]', 'var g []byte', r.choice(['g = append(g, byte(I), 2, 3, 4)', 'for j := 0; j < 6; j++ { g = append(g, byte(I*7+j)) }'])))
        else:
            c = r.random()
            if c < .62:
                inits, gs = ['n: I'], []
                for f, ft in FIELDS:
                    if r.random() < .2:
                        e = s.cons(ft, [], 2)
                        inits.append(f'{f}: {e[0]}')
                lit = 'S{' + ', '.join(inits) + '}'
                post = r.choice(['r.x[0] = byte(I)', 'r.x[1], r.b = byte(I), append(r.b, byte(I), 1, 2, 3)', 'r.b = []byte{byte(I), 5, 6, 7}', 'r.b = append(r.b, byte(I), 9, 9, 9)'])
                if c < .4:
                    out.append((f'r := &{lit}', f'kr = {lit}\n\t\tr := &kr', 'var kr S', post)); sc.append(V('r', PS, 7, ro=r.random() < .5))
                elif c < .48:
                    out.append((f'r := new(S)', f'kr = S{{}}\n\t\tr := &kr', 'var kr S', 'r.n = I; ' + post)); sc.append(V('r', PS, 7, ro=r.random() < .5))
                else:
                    out.append((f'var r S', 'r = S{}', 'var r S', 'r.n = I; ' + post)); sc.append(V('r', S, 7))
            elif c < .7:
                out.append(('r := &Box[[]byte]{}', 'kr = Box[[]byte]{}\n\t\tr := &kr', 'var kr Box[[]byte]', 'r.v = []byte{byte(I), 1, 2, 3}')); sc.append(V('r', PBX, 7, ro=r.random() < .5))
            else:
                t = r.choice([LB, LB, LS, LY, LPB, VS])
                el = t[2:] if t != L else 'L'
                e0 = {LB: 'r[0] = []byte{byte(I), 1, 2, 3}', LS: 'r[0] = &S{n: I}', LY: 'r[0] = &[]byte{byte(I)}[0]', LPB: 'r[0] = &[]byte{byte(I), 2, 3, 4}', VS: 'r[0].n = I; r[1].x[0] = byte(I)', L: 'r[0] = make(L, I)'}[t]
                if t == LPB:
                    e0 = 'r[0] = ref([]byte{byte(I), 2, 3, 4})'
                n = r.choice(['2', '3', '2+I%2', 'h.z'])
                out.append((f'r := make([]{el}, {n})', f'r := remake(&kr, {n})', f'var kr []{el}', e0)); sc.append(V('r', t, 7, ro=r.random() < .5))
        return out

    def main(s):
        r = s.r
        for i in range(r.choice([1, 2, 2, 3, 4]) if not s.focus else r.choice([1, 1, 2, 3])):
            s.helper(i)
        s.inmain, s.pure, s.lib = True, False, True
        if s.careful:
            s.pcall = .85
        head = len(s.out)
        s.emit(0, f'func f{s.k}(h *H) {{')
        outer = []
        for i in range(r.randint(2, 4) if not s.focus else r.randint(1, 2)):
            t = s.pick_ty(); v = f'o{i}'
            rt = [u for h in s.helpers for u in h['res']]
            if rt and r.random() < .75:
                t = r.choice(rt)
                t = r.choice([t, t, t, {B: LB, PS: LS, PB: LPB, Y: LY, L: L}.get(t, t), {B: BX, PS: BS}.get(t, t), DEREF.get(t, t)])
            e = s.cons(t, [], 2) if r.random() < .6 else None
            s.emit(1, f'var {v} {t}' + (f' = {e[0]}' if e and not e[2] else ''))
            outer.append(V(v, t, 1.5, outer=True))
        if r.random() < .08:
            s.emit(1, 'var fo func() []byte'); outer.append(V('fo', F, 0.0001, outer=True))
        dig = [f'h.{SHORT[v.ty]}({v.name}, 3)' for v in outer]
        if s.glob:
            dig += ['h.B(gB, 3)', 'h.PB(gPB, 3)', 'h.PS(gPS, 3)']
        dd = r.random()
        if dd < .1:
            s.emit(1, 'defer func() { ' + '; '.join(dig) + ' }()')
        sc = list(outer)
        st = s.sites(sc)
        s.emit(1, '//HOIST ' + '; '.join(x[2] for x in st))
        lab = r.random() < .1
        loop = r.choice(['for I = 0; I < 5; I++ {', 'for i := 0; i < 5; i++ {', 'for i := range 5 {', 'for i := range h.n {', 'for i := 0; ; i++ {'])
        if loop.startswith('for I ') and s.kind == 'typed':
            loop = 'for i := 0; i < 5; i++ {'
        if lab:
            s.emit(0, 'loop:')
        s.emit(1, loop)
        if 'for I' not in loop:
            s.emit(2, 'I = i')
        if '; ; ' in loop:
            s.emit(2, 'if i > 4 {'); s.emit(3, 'break'); s.emit(2, '}')
        split = r.random() < .3 and len(st) > 1
        s.hot = {'g', 'r', 'b0', 'b1', 'b2'} & ({v.name for v in sc} | {'g'} if s.kind == 'growth' else {v.name for v in sc})
        for a, f, _, post in st:
            s.emit(2, f'//SITE {a} //FORCED {f}'.replace('\n', '\\n'))
            s.emit(2, post)
            if split:
                q = st.index((a, f, _, post)) + 1
                later = {f'b{j}' for j in range(q, 3)}
                cur = [v for v in sc if v.name not in later]
                sc = s.stmts(2, cur, 1, 1) + [v for v in sc if v.name in later]
        if s.kind == 'growth':
            gsc = sc
            for _ in range(r.randint(1, 3)):
                s.growuse(gsc)
        if s.careful and s.kind != 'growth':
            for _ in range(6):
                if s.results & s.hot:
                    break
                q, w = [h for h in s.helpers if h['res']], s.helpers
                if not q:
                    break
                s.helpers = q; s.pcall = 9
                s.stmt(2, sc, 0)
                s.helpers = w; s.pcall = .8
        n = r.choice([1, 2, 2, 3, 3, 4, 5]) if not s.focus else r.choice([0, 0, 0, 1, 2])
        cut = r.randint(0, n)
        sc = s.stmts(2, sc, cut, 0)
        if r.random() < (.08 if s.focus else .25):
            s.emit(2, f'if {paren2(s.cond(sc))} {{')
            s.stmts(3, sc, r.randint(0, 1), 1)
            s.emit(3, r.choice(['continue', 'continue', 'break', 'return'] + (['continue loop', 'break loop'] if lab else [])))
            s.emit(2, '}')
        if lab:
            s.emit(2, 'if I > 9 { break loop }')
        if r.random() < .7 and s.kind != 'growth':
            sv = [v for v in sc if v.name in ('b0', 'b1', 'b2', 'r')]
            for v in sv:
                s.emit(2, f'h.{SHORT[v.ty]}({v.name}, 2)')
        sc = s.stmts(2, sc, n - cut, 0)
        for q in (.85, .4, .2):
            if r.random() < q:
                s.sink(sc)
        if s.kind == 'growth':
            s.growuse(sc); s.emit(2, 'h.G(g)')
        for v in sc:
            if v.name[0] == 'v' and r.random() < .3 and v.ty != F:
                s.emit(2, f'h.{SHORT[v.ty]}({v.name}, 2)')
        for x in dig:
            s.emit(2, x)
        s.emit(1, '}')
        for x in dig:
            s.emit(1, x)
        s.emit(0, '}')
        return s.out

    def sink(s, sc):
        """Store a value derived from the site in a variable that outlives the iteration."""
        r = s.r
        loc = [v for v in sc if v.name in s.hot and v.name in s.results] if s.careful else [v for v in sc if v.name in s.hot and v.name[0] == 'v'] or [v for v in sc if v.name in s.hot and not v.outer]
        outs = [v for v in sc if v.outer and v.ty != F]
        for _ in range(30):
            if not loc:
                return
            src = r.choice(loc)
            e = (src.name, src.ty, [], True)
            for _ in range(r.choice([0, 0, 0, 1, 1, 2])):
                e = r.choice(s.steps(e) or [e])
            dst = r.choice(outs)
            lv = (dst.name, dst.ty, [], True)
            for _ in range(r.choice([0, 0, 1, 1, 2, 3])):
                q = [y for y in s.steps(lv) if y[3]]
                lv = r.choice(q) if q else lv
            if lv[0].startswith('(&') or len(e[0]) > 60:
                continue
            g = ([r.choice(['I == 1', 'I == 2', 'I < 3', 'I%2 == 0'])] if r.random() < .9 else []) + lv[2] + e[2]
            el = {LS: PS, LB: B, LPB: PB, LY: Y, L: L, VS: S}.get(lv[1])
            if lv[1] == e[1]:
                x = f'{lv[0]} = {e[0]}'
            elif el == e[1]:
                x = f'{lv[0]} = append({lv[0]}, {e[0]})'
            elif e[1] == PTR.get(lv[1]):
                x = f'{lv[0]} = *{e[0]}'; g += [f'{e[0]} != nil']
            elif lv[1] == PTR.get(e[1]):
                x = f'{lv[0]} = ref({e[0]})'
            else:
                continue
            g = conj(g)
            s.emit(2, f'if {g} {{ {x} }}' if g else x)
            return

    def growuse(s, sc):
        r = s.r
        hs = [h for h in s.helpers if B in h['par']]
        c = r.random()
        if c < .55 and hs:
            h = r.choice(hs)
            x, g = [], []
            used = False
            for p in h['par']:
                if p == B and (not used or r.random() < .3):
                    x.append(r.choice(['g', 'g', 'g[1:]'])); used = True
                else:
                    e = s.expr(p, sc, 2); x.append(e[0]); g += e[2]
            if h['rec']:
                x.append('1')
            call = f'{paren(x[0])}.{h["name"]}({", ".join(x[1:])})' if h['meth'] else f'{h["name"]}({", ".join(x)})'
            if h['meth'] and h['par'][0] == PS:
                g.append(f'{x[0]} != nil')
            if h['res']:
                tg = []
                for t in h['res']:
                    v = s.new(); s.emit(2, f'var {v} {t}'); s.emit(2, f'_ = {v}'); tg.append(v); sc.append(V(v, t, 5))
                call = f'{", ".join(tg)} = {call}'
            return s.guarded(2, g, call)
        if c < .65:
            return s.emit(2, f'g[{r.randrange(4)}] = byte(I+{r.randrange(9)})')
        if c < .75:
            v = s.walk(sc, B, True)
            if v:
                return s.guarded(2, v[2], f'{v[0]} = append({v[0]}, g...)')
        if c < .85:
            v = s.walk(sc, B)
            if v:
                return s.guarded(2, v[2], f'copy({v[0]}, g)')
        if c < .95:
            v = s.walk(sc, B)
            if v:
                return s.guarded(2, v[2], f'g = append(g, {v[0]}...)')


def conj(g):
    g = list(dict.fromkeys(g))
    return ' && '.join(f'({x})' if '{' in x else x for x in g)


def paren2(x):
    return f'({x})' if '{' in x else x


def paren(x):
    return f'({x})' if x[0] in '&*[' or x.startswith('ref') else x


class Cell(Fn):
    """Small functions about variables, their addresses and merges of those: T, *T, **T for T = []byte, *S or *byte."""

    def ty(s, l):
        """0, 1, 2: T, *T, **T; X: a struct value with a *T; P: a pointer to a struct with a T; A: a slice of T."""
        return {'X': f'Box[*{s.T}]', 'P': f'*Box[{s.T}]', 'A': f'[]{s.T}'}.get(l) or '*' * l + s.T

    def add(s, v, l, *lists):
        for q in lists:
            q += {'X': [(f'{v}.v', 1)], 'P': [(f'{v}.v', 0)], 'A': [(f'{v}[0]', 0), (f'{v}[1]', 0)]}.get(l, [(v, l)])
        if isinstance(l, str):
            s.car.append((v, l))

    def e(s, l, d=0):
        """An expression of level l over the variables in scope."""
        r = s.r
        if isinstance(l, str):
            q = [v for v, k in s.car if k == l]
            if q and r.random() < .6:
                return r.choice(q)
            if l == 'X':
                return f'Box[*{s.T}]{{{s.e(1)}}}'
            if l == 'P':
                return f'(&Box[{s.T}]{{{s.e(0)}}})'
            return f'[]{s.T}{{{s.e(0)}, {s.e(0)}}}'
        for _ in range(12):
            v, k = r.choices(s.sc, [w for _, _, w in s.sw()])[0]
            x = v
            if k == l and r.random() < .75:
                pass
            elif k > l:
                x = '*' * (k - l) + v
            elif k == l - 1:
                x = '&' + v
            elif k != l:
                continue
            if s.T == PS and s.fld and r.random() < .35:
                if l == 0 and x[0] != '&':
                    s.need.append(f'{x} != nil'); return f'({x}).next' if x[0] == '*' else f'{x}.next'
                if l == 1 and k in (0, 1, 2):
                    z = '*' * k + v
                    s.need.append(f'{z} != nil'); return f'&({z}).next' if k else f'&{z}.next'
            if s.T == B and l == 0 and r.random() < .15:
                y = f'({x})' if x[0] == '*' else x
                s.need.append(f'len({y}) > 2'); return y + r.choice(['[1:]', '[:2]', '[:2:2]'])
            return x
        return s.lit(l)

    def lit(s, l):
        if isinstance(l, str):
            return {'X': f'Box[*{s.T}]{{ref({s.lit(0)})}}', 'P': f'(&Box[{s.T}]{{{s.lit(0)}}})', 'A': f'[]{s.T}{{{s.lit(0)}, {s.lit(0)}}}'}[l]
        x = LEAF[s.T] % s.r.randrange(200)
        for _ in range(l):
            x = f'ref({x})'
        return x

    def sw(s):
        return [(v, k, (3 if v in s.recent else 1)) for v, k in s.sc]

    def c(s):
        r = s.r
        return r.choice(['I == 1', 'I == 2', 'I%2 == 0', 'I%2 == 1', 'I > 2', 'I < 3', 'I >= 0', 'I > 9', 'I == 0', 'I%3 == 1'])

    def put(s, ind, x, cond=None):
        g = conj(([cond] if cond else []) + s.need); s.need = []
        s.emit(ind, f'if {g} {{ {x} }}' if g else x)

    def decl(s, ind, l=None):
        r = s.r
        l = r.choice([0, 0, 0, 1, 1, 1, 1, 2, 2]) if l is None else l
        x = s.e(l); v = s.new('c'); g = conj(s.need); s.need = []
        if g:
            s.emit(ind, f'var {v} {s.ty(l)}'); s.emit(ind, f'if {g} {{ {v} = {x} }}')
        else:
            s.emit(ind, f'{v} := {x}')
        s.emit(ind, f'_ = {v}')
        s.sc.append((v, l)); s.recent = (s.recent + [v])[-3:]
        s.loc.append((v, l))

    def lval(s, l):
        """A variable of level l, or one that an address leads to."""
        r = s.r
        c = [(v, k) for v, k in s.sc if k > l and not (s.quiet and v[0] in 'pg')]
        q = [(v, k) for v, k in s.loc if k == l]
        if c and (not q or r.random() < .55):
            v, k = r.choice(c)
            return '*' * (k - l) + v
        if q:
            return r.choice(q)[0]
        return None

    def op(s, ind, depth=0):
        r = s.r
        c = r.random()
        if c < .035 and depth == 0:
            l = r.choice('XPA'); x = s.e(l)
            if s.need:
                s.need = []; return
            v = s.new('k'); s.emit(ind, f'{v} := {x}'); s.emit(ind, f'_ = {v}')
            return s.add(v, l, s.sc, s.loc)
        if c < .34:
            return s.decl(ind)
        if c < .72:
            l = r.choice([0, 0, 0, 0, 1, 1, 1, 2])
            v = s.lval(l)
            if not v:
                return s.decl(ind)
            x = s.e(l)
            if x == v:
                s.need = []
                return
            if s.T == PS and s.fld and l == 0 and r.random() < .3:
                w = f'({v})' if v[0] == '*' else v
                s.need.insert(0, f'{v} != nil'); v = f'{w}.next'
            return s.put(ind, f'{v} = {x}', s.c() if r.random() < .6 else None)
        if c < .77:
            l = r.choice([0, 0, 1])
            a, b = s.lval(l), s.lval(l)
            if a and b and a != b:
                return s.put(ind, f'{a}, {b} = {b}, {a}', s.c() if r.random() < .5 else None)
            return
        if c < .85 and depth < 2:
            j = s.new('j')
            s.emit(ind, r.choice([f'for {j} := 0; {j} < 2; {j}++ {{', 'for range 2 {', 'for range 3 {']))
            keep = list(s.sc), list(s.loc), list(s.car)
            for _ in range(r.randint(1, 3)):
                s.op(ind + 1, depth + 1)
            s.sc, s.loc, s.car = keep
            return s.emit(ind, '}')
        if c < .91 and depth < 2:
            s.emit(ind, f'if {s.c()} {{')
            keep = list(s.sc), list(s.loc), list(s.car)
            s.op(ind + 1, depth + 1); s.op(ind + 1, depth + 1)
            s.sc, s.loc, s.car = map(list, keep)
            if r.random() < .5:
                s.emit(ind, '} else {'); s.op(ind + 1, depth + 1)
                s.sc, s.loc, s.car = keep
            return s.emit(ind, '}')
        if c < .94:
            v = s.new('a')
            a, b = s.e(0), s.e(0)
            if s.need:
                s.need = []; return
            if r.random() < .5:
                s.emit(ind, f'{v} := [2]{s.T}{{{a}, {b}}}'); f = f'{v}[1]'
                if r.random() < .5:
                    s.emit(ind, f'{v}s := {v}[:]'); s.emit(ind, f'_ = {v}s'); s.loc.append((f'{v}s[0]', 0))
            else:
                s.emit(ind, f'{v} := struct{{ a, b {s.T} }}{{{a}, {b}}}'); f = f'{v}.b'
            s.emit(ind, f'_ = {v}'); s.sc.append((f, 0)); s.loc.append((f, 0))
            return
        if s.helpers:
            s.callh(ind)

    def callh(s, ind):
        r = s.r
        h = r.choice(s.helpers)
        a = [s.e(l) for l in h['par']]
        x = f'{h["name"]}({", ".join(a)})'
        if not h['res']:
            return s.put(ind, x)
        vs = []
        n0 = s.need; s.need = []
        for l in h['res']:
            v = s.new('c'); vs.append(v); s.emit(ind, f'var {v} {s.ty(l)}'); s.emit(ind, f'_ = {v}')
        s.need = n0
        s.put(ind, f'{", ".join(vs)} = {x}', s.c() if r.random() < .15 else None)
        if any(isinstance(l, str) for l in h['res']) and 'if ' in s.out[-1]:
            return  # may be the zero value
        for v, l in zip(vs, h['res']):
            s.add(v, l, s.sc, s.loc)
        s.recent = vs

    # ---- recursion mode (RECUR=1): cycles of 1 to 5 functions
    def recsig(s, i):
        r = s.r
        par = [0] + [r.choice([0, 0, 0, 1, 1, 1, 2]) for _ in range(r.randint(1, 3))]
        r.shuffle(par)
        res = [r.choice([0, 0, 0, 1, 1, 2]) for _ in range(r.choice([0, 1, 1, 2, 2, 3]))]
        return dict(name=f'f{s.k}h{i}', par=par, res=res, form=r.choice(['f', 'f', 'f', 'm', 'e', 'x']))

    def recname(s, h):
        n = h['name']
        return {'f': n, 'm': f'RM{{}}.{n}', 'e': f'RE{{}}.{n}', 'x': f'(&RP{{}}).{n}'}['f' if s.generic else h['form']]

    def reccall(s, ind, h, depth, own=None):
        r = s.r
        if own and r.random() < .5 and sorted(h['par']) == sorted(own['par']):  # a permutation of the parameters
            by = {}
            for j, l in enumerate(own['par']):
                by.setdefault(l, []).append(f'p{j}')
            for q in by.values():
                r.shuffle(q)
            a = [by[l].pop() for l in h['par']]
        else:
            a = [s.e(l) for l in h['par']]
        x = f'{s.recname(h)}({", ".join(a + [depth])})'
        g = 'n > 0' if own else None
        z = r.random()
        if not h['res'] or z < .15:
            if z < .06:
                x = 'defer ' + x
            elif z < .09 and not s.generic:
                x = f'func() {{ {x} }}()'
            return s.put(ind, x, g)
        n0 = s.need; s.need = []; vs = []
        for l in h['res']:
            if r.random() < .3 and s.lval(l):
                v = s.lval(l)
                if v in vs: v = '_'
            else:
                v = s.new('c'); y = s.e(l)
                if s.need: y = s.lit(l); s.need = []
                s.emit(ind, f'{v} := {y}'); s.emit(ind, f'_ = {v}')
            vs.append(v)
        s.need = n0
        s.put(ind, f'{", ".join(vs)} = {x}', g)
        for v, l in zip(vs, h['res']):
            if v != '_' and v[0] == 'c' and (v, l) not in s.sc:
                s.add(v, l, s.sc, s.loc)
        s.recent = [v for v in vs if v[0] == 'c'] or s.recent

    def rechelper(s, i, sigs):
        r = s.r
        s.need, s.recent, s.loc, s.hotv, s.car = [], [], [], [], []
        h = sigs[i]
        s.quiet, s.fld = r.random() < .55, r.random() < .5
        s.sc, s.loc = [], []
        for j, l in enumerate(h['par']):
            s.add(f'p{j}', l, *([s.sc, s.loc] if r.random() < .5 else [s.sc]))
        s.recent = [f'p{h["par"].index(0)}']
        if s.g:
            s.sc.append((s.g, 0))
        ps = [f'p{j} {s.ty(l)}' for j, l in enumerate(h['par'])] + ['n int']
        rcv = '' if s.generic else {'f': '', 'm': '(RM) ', 'e': '(RM) ', 'x': '(*RP) '}[h['form']]
        s.emit(0, f'func {rcv}{h["name"]}{"[T any]" if s.generic else ""}({", ".join(ps)}) ({", ".join(s.ty(l) for l in h["res"])}) {{')
        if s.generic:
            s.emit(1, 'var zz T'); s.emit(1, '_ = zz')
        def back(cond):
            for _ in range(8):
                s.need = []; q = [s.e(l) for l in h['res']]
                if not s.need: break
            else:
                q = [s.lit(l) for l in h['res']]
            s.need = []
            s.emit(1, (f'if {cond} {{ ' if cond else '') + ('return ' + ', '.join(q)).strip() + (' }' if cond else ''))
        if r.random() < .4: back('n == 0')
        if r.random() < .5: s.decl(1)
        calls = [sigs[(i + 1) % len(sigs)]] + [r.choice(sigs) for _ in range(r.choice([0, 0, 1, 1, 2]))]
        for c in calls:
            for _ in range(r.randint(0, 2)): s.op(1)
            s.reccall(1, c, 'n-1', h)
        for _ in range(r.randint(0, 2)): s.op(1)
        if r.random() < .3: back(s.c())
        if h['res']: back(None)
        s.emit(0, '}')

    def cellhelper(s, i):
        r = s.r
        s.need, s.recent, s.loc, s.hotv, s.car = [], [], [], [], []
        h = dict(name=f'f{s.k}h{i}')
        s.quiet, s.fld = r.random() < .55, r.random() < .5
        h['par'] = [0] + r.choice([[], [], [], [0], [0], [1], [1], [2], [1, 1], [0, 1], [2, 0], [r.choice('XPA')]])
        r.shuffle(h['par'])
        h['res'] = r.choice([[], [0], [0], [1], [1], [1], [2], [2], [0, 1], [1, 0], [0, 0], [r.choice('XPA')], [r.choice('XXPA'), 0]])
        named = h['res'] and r.random() < .25
        ps = [f'p{j} {s.ty(l)}' for j, l in enumerate(h['par'])]
        s.sc, s.loc = [], []
        for j, l in enumerate(h['par']):
            s.add(f'p{j}', l, *([s.sc, s.loc] if r.random() < .4 else [s.sc]))
        s.recent = [f'p{h["par"].index(0)}']
        if s.g:
            s.sc.append((s.g, 0))
        rs = ', '.join((f'r{j} ' if named else '') + s.ty(l) for j, l in enumerate(h['res']))
        s.emit(0, f'func {h["name"]}{"[T any]" if s.generic else ""}({", ".join(ps)}) ({rs}) {{')
        if s.generic:
            s.emit(1, 'var zz T'); s.emit(1, '_ = zz')
        if named:
            s.loc += [(f'r{j}', l) for j, l in enumerate(h['res']) if not isinstance(l, str)]
        if r.random() < .8:
            s.decl(1, 0); s.decl(1, 1)
        for _ in range(r.randint(1, 6)):
            s.op(1)
        if h['res'] and r.random() < .2:
            q = [s.e(l) for l in h['res']]
            g = conj([s.c()] + s.need); s.need = []
            s.emit(1, f'if {g} {{ return {", ".join(q)} }}')
        if h['res']:
            for _ in range(8):
                s.need = []
                q = [s.e(l) for l in h['res']]
                if not s.need:
                    break
            else:
                q = [s.lit(l) for l in h['res']]
            s.need = []
            s.emit(1, 'return ' + ', '.join(q))
        s.emit(0, '}')
        s.helpers.append(h)

    def main(s):
        r = s.r
        base = []
        st = s.sites(base)
        s.T = B if s.kind != 'typed' else PS if base[0].ty in (S, PS) else base[0].ty
        s.g = {B: 'gB', PS: 'gPS'}.get(s.T) if r.random() < .35 else None
        if s.kind != 'typed' and r.random() < .12:
            s.T, s.g = Y, None
        if RECUR:
            T, g = s.T, s.g
            s.generic = r.random() < .2
            if s.generic:
                s.T, s.g = 'T', None
                LEAF['T'] = 'zz/*%d*/'
            sigs = [s.recsig(i) for i in range(r.choice([1, 2, 2, 3, 4, 5]))]
            for i in range(len(sigs)):
                s.rechelper(i, sigs)
            s.T, s.g = T, g
            s.recs = sigs
        for i in range(0 if RECUR else r.choice([1, 1, 2, 2, 3])):
            T, g = s.T, s.g
            s.generic = i == 0 and r.random() < .2
            if s.generic:
                s.T, s.g = 'T', None
                LEAF['T'] = 'zz/*%d*/'
            s.cellhelper(i)
            s.T, s.g = T, g
        s.need, s.recent, s.loc, s.hotv, s.car, s.quiet, s.fld = [], [], [], [], [], False, True
        s.emit(0, f'func f{s.k}(h *H) {{')
        outer = []
        for i in range(r.randint(1, 3)):
            l = r.choice([0, 0, 1, 1, 2])
            v = f'o{i}'
            s.emit(1, f'{v} := {s.lit(l)}'); outer.append((v, l))
        arr = r.random() < .3
        if arr:
            s.emit(1, f'var os []{s.T}')
        D = SHORT[s.T]
        dg = lambda v, l, d: (f'if {conj([f"{chr(42) * q}{v} != nil" for q in range(l)])} {{ h.{D}({"*" * l}{v}, {d}) }}' if l else f'h.{D}({v}, {d})')
        dig = [dg(v, l, 3) for v, l in outer]
        if arr:
            dig.append(f'for _, x := range os {{ h.{D}(x, 3) }}')
        if s.g:
            dig.append(f'h.{D}({s.g}, 3)')
        aft = None
        nest = r.random() < .15
        if nest:
            s.emit(1, 'for range 2 {')
        if r.random() < .3:
            aft = ('oz', r.choice([0, 1, 2]))
            s.emit(1, f'var oz {s.ty(aft[1])}' if r.random() < .5 else f'oz := {s.lit(aft[1])}')
            s.emit(1, '_ = oz')
        s.emit(1, '//HOIST ' + '; '.join(x[2] for x in st))
        s.emit(1, r.choice(['for I = 0; I < 5; I++ {', 'for i := range 5 {', 'for i := range h.n {', 'for i := 0; i < 5; i++ {']) if s.kind != 'typed' else 'for i := range 5 {')
        if 'I = 0' not in s.out[-1]:
            s.emit(2, 'I = i')
        for a, f, _, post in st:
            s.emit(2, f'//SITE {a} //FORCED {f}'.replace('\n', '\\n')); s.emit(2, post)
        if s.T == PS:
            s.emit(2, 'r.n = I')
        hot = ['&r' if v.ty == S else v.name for v in base]
        if s.kind == 'growth':
            hot = ['g']
        s.sc = list(outer) + ([(s.g, 0)] if s.g else [])
        s.loc = list(outer)
        hot0 = [f'&{x}[{r.randrange(4)}]' for x in hot] if s.T == Y else hot
        res = []
        for _ in range(r.choice([1, 1, 2, 3])):
            h = r.choice(s.recs if RECUR else s.helpers)
            a = []
            for l in h['par']:
                q = [v for v, k in res + s.car if k == l]
                if isinstance(l, str):
                    x = r.choice(hot0)
                    a.append(r.choice(q) if q and r.random() < .5 else s.lit(l) if r.random() < .5 or l == 'X' else f'(&Box[{s.T}]{{{x}}})' if l == 'P' else f'[]{s.T}{{{x}, {s.lit(0)}}}')
                elif l == 0 and (r.random() < .8 or not q):
                    x = r.choice(hot0)
                    a.append(x + '[1:]' if s.T == B and x[0] != 'm' and r.random() < .15 else x)
                elif q and r.random() < .5:
                    a.append(r.choice(q))
                else:
                    o = [v for v, k in outer if k == l] + ['&' + v for v, k in outer if k == l - 1]
                    a.append(r.choice(o) if o else s.lit(l))
            x = f'{s.recname(h)}({", ".join(a + [str(r.choice([0, 1, 1, 2, 2, 3, 4]))])})' if RECUR else f'{h["name"]}({", ".join(a)})'
            if h['res']:
                vs = [s.new('c') for _ in h['res']]
                if r.random() < .7:
                    s.emit(2, f'{", ".join(vs)} := {x}')
                else:
                    for v, l in zip(vs, h['res']):
                        s.emit(2, f'var {v} {s.ty(l)}')
                    s.emit(2, f'if {s.c()} {{ {", ".join(vs)} = {x} }} else {{ {", ".join(vs)} = {", ".join(s.lit(l) for l in h["res"])} }}')
                for v, l in zip(vs, h['res']):
                    s.emit(2, f'_ = {v}'); s.add(v, l, res)
            else:
                s.emit(2, x if r.random() < .6 else f'if {s.c()} {{ {x} }}')
        for _ in range(r.choice([0, 0, 0, 1, 1, 2, 3])):  # merges and loads in the loop body itself
            if s.kind == 'growth' or not res:
                break
            z = r.random()
            v, l = r.choice(res + [(x, 0) for x in hot0])
            others = [x for x, k in res if k == l] + [('&' + x if k == l - 1 else x) for x, k in outer if k in (l, l - 1)] + (hot0 if l == 0 else []) + [s.lit(l)]
            w = s.new('w')
            if z < .3 and l:
                s.emit(2, f'var {w} {s.ty(l - 1)}'); s.emit(2, f'if {v} != nil {{ {w} = *{v} }}'); res.append((w, l - 1))
            elif z < .65:
                s.emit(2, f'{w} := {v}'); s.emit(2, f'if {s.c()} {{ {w} = {r.choice(others)} }}'); res.append((w, l))
            elif z < .85:
                y = s.new('w')
                s.emit(2, f'{w}, {y} := {v}, {r.choice(others)}'); s.emit(2, f'for range {r.choice(["2", "3", "I"])} {{ {w}, {y} = {y}, {w} }}')
                res += [(w, l), (y, l)]
            else:
                s.emit(2, f'var {w} {s.ty(l)}'); s.emit(2, f'switch {{ case {s.c()}: {w} = {v}; fallthrough; case {s.c()}: _ = {w}; default: {w} = {r.choice(others)} }}'); res.append((w, l))
            s.emit(2, f'_ = {w}')
        if aft:
            q = [(v, l) for v, l in res if l == aft[1]]
            if q:
                x = r.choice(q)[0]
                s.emit(2, r.choice([f'{aft[0]} = {x}', f'{aft[0]} = {x}', f'if {s.c()} {{ {aft[0]} = {x} }}']))
                s.emit(2, f'if {s.c()} {{ {r.choice(["break", "break", "continue"])} }}')
        for _ in range(r.choice([0, 1, 2, 2, 3])):
            if not res:
                break
            v, k = r.choice(res); ov, ol = r.choice(outer)
            m = r.randint(0, min(k, ol)); x = '*' * (k - m) + v; o = '*' * (ol - m) + ov
            if arr and r.random() < .5:
                o = None
            z = conj([r.choice(['I == 0', 'I == 1', 'I == 2', 'I%2 == 0', 'I < 3', 'I%2 == 1', s.c()])] + [f'{"*" * q}{v} != nil' for q in range(k - m if o else k)])
            s.emit(2, f'if {z} {{ {o} = {x} }}' if o else f'if {z} {{ os = append(os, {"*" * k}{v}) }}')
        if r.random() < .3:
            for v, l in res:
                s.emit(2, dg(v, l, 2))
        if s.kind == 'growth':
            s.emit(2, 'h.G(g)')
        for x in dig:
            s.emit(2, x)
        s.emit(1, '}')
        if aft:
            s.emit(1, dg(aft[0], aft[1], 3))
        if nest:
            s.emit(1, '}')
        for x in dig:
            s.emit(1, x)
        s.emit(0, '}')
        return s.out


KINDS = ['bytes', 'growth', 'typed', 'regions']


def main():
    seed, n, out = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
    kinds = os.environ.get('KINDS', ','.join(KINDS)).split(',')
    r = random.Random(seed)
    body, km = [], {}
    for k in range(n):
        kind = kinds[k % len(kinds)]
        km[f'f{k}'] = kind
        rr = random.Random(r.getrandbits(60))
        fn = (Cell if rr.random() < float(os.environ.get('CELL', '.6')) else Fn)(rr, k, kind)
        body += fn.main() + ['']
    body.append('func main() {')
    body += [f'\trun{k}()' for k in range(n)] + ['}']
    for k in range(n):
        body.append(f'func run{k}() {{ h := &H{{z: 6, n: 5}}; defer h.end({k}); f{k}(h) }}')
    o, f = [], []
    for x in body:
        t = x.strip()
        if t.startswith('//HOIST'):
            f.append(t[8:])
        elif t.startswith('//SITE'):
            a, b = t[7:].split(' //FORCED ')
            o.append(x[:len(x) - len(t)] + a); f.append(b.replace('\\n', '\n'))
        else:
            o.append(x); f.append(x)
    for d, c in (('orig', o), ('forced', f)):
        os.makedirs(f'{out}/{d}', exist_ok=True)
        open(f'{out}/{d}/go.mod', 'w').write('module fz\n\ngo 1.24\n')
        open(f'{out}/{d}/main.go', 'w').write('package main\n\n' + LIB + '\ntype RM struct{}\ntype RE struct{ RM }\ntype RP struct{ _ int }\n' + '\n' + '\n'.join(c) + '\n')
    json.dump(km, open(f'{out}/kinds.json', 'w'))


main()
