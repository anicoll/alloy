"""gen.py SEED N DIR: DIR/an is the program that is analysed, DIR/run the same, line by line, with every allocation registered."""
import random,sys,re,os
HERE=os.path.dirname(os.path.abspath(__file__))
def func(R,k):
    ns=[];sl=[];mp=[];hs=[];anys=[];L=[]   # variables by type
    cnt=[0]
    def new(p): cnt[0]+=1; return f'{p}{cnt[0]}'
    def n(): return R.choice(ns)
    def v():   # something to store in an interface
        c=R.random()
        if c<.72 or not(sl or mp or hs or anys): return n()
        return R.choice(sl+mp+hs+anys)
    def rec():
        x=new('r'); f=[]
        if ns and R.random()<.65: f.append(R.choice(['n: %s','n: %s','a: %s','z: [2]*N{%s}'])%n())
        if ns and R.random()<.2: f.append('b: %s'%v())
        L.append(f'{x} := &N{{{", ".join(f)}}} /*O:{x}*/'); ns.append(x)
    rec()
    todo=['rec']*R.choice([1,1,2,3])
    if R.random()<.15: todo.append('slice')
    if R.random()<.12: todo.append('map')
    if R.random()<.12: todo.append('h')
    if R.random()<.12: todo.append('loop')
    calls=R.random()<.75; ops=R.randint(1,6); rich=R.random()
    todo+=['op']*ops; first=todo[0]; R.shuffle(todo)
    body=0
    def g(): return R.choice(['g0','g1','g2','g3'])
    def op():
        c=R.random()
        simple=[
          lambda:f'{n()}.n = {n()}', lambda:f'{n()}.n = {n()}', lambda:f'{n()}.a = {v()}', lambda:f'{n()}.b = {v()}', lambda:f'{n()}.z[{R.randint(0,1)}] = {n()}',
          lambda:(lambda x:f'{x}.l = append({x}.l, {n()}) /*P:{x}.l*/')(n()),
          lambda:f'{g()} = {v()}', lambda:f'{g()} = {v()}', lambda:f'gn = {n()}', lambda:f'*a1 = {v()}', lambda:f'*a2 = {v()}', lambda:f'ap.n = {n()}', lambda:f'ap.a = {v()}',
          lambda:f'ch <- {v()}', lambda:(lambda x:f'gf = func() any {{ return {x} }}')(v()), lambda:(lambda x:f'gf = func() any {{ _ = {x}.n; return {x} }}')(n()),
          lambda:f'{n()}.n = nil', lambda:f'{n()}.a = ap', lambda:f'{n()}.n = {n()}.n', lambda:f'{g()} = {n()}.n', lambda:f'{g()} = {n()}.a', lambda:f'{g()} = &{n()}.a',
          lambda:f'{n()}.a = &{n()}.b', lambda:f'*a1 = {g()}', lambda:f'o1 = {v()}', lambda:f'o2 = {v()}', lambda:f'o1 = {n()}.n',
          lambda:f'{g()} = {n()}.l', lambda:f'{g()} = {n()}.z[0]',
        ]
        def var():
            x=new('v'); s=f'{x} := {n()}; p{x} := &{x}; {R.choice(["g1 = p"+x,"(*p"+x+").n = "+n(),"*p"+x+" = "+n(),n()+".a = p"+x,"*a1 = p"+x,"ap.b = p"+x, "show(p"+x+")"])}'
            ns.append(x); return s
        def anyvar():
            x=new('v'); s=f'var {x} any = {v()}'; anys.append(x)
            return s+f'; {R.choice(["put(&%s, %s)"%(x,v()),"_ = "+x,"g2 = &"+x,"wrap(&%s)"%x if 0 else "_ = &"+x,"%s.a = &%s"%(n(),x)])}'
        def load():
            x=new('w'); s=f'{x} := {n()}.n; if {x} == nil {{ {x} = {n()} }}'; ns.append(x); return s
        def phi():
            x=new('w'); s=f'{x} := {n()}; if x > {R.randint(0,8)} {{ {x} = {n()} }}'; ns.append(x); return s
        call=[
          'put(a1, V)','put(a2, V)','put(a1, V)','put(&N.a, V)','put(&N.b, V)','putg(a1, V)','putg(&N.a, V)','swap(a1, a2, V)','swap(&N.a, a1, V)','swap(&N.a, &N.b, V)','into(a1, V)','into(&N.a, V)','putNext(a1, N)','putNext(&N.a, N)','putNext2(a2, N)',
          'link(N, N)','link(N, N)','link(ap, N)','linkA(N, V)','linkA(ap, V)','linkZ(N, N)','linkZ(ap, N)','link2(N, N)','link2(ap, N)','linkDeep(N, N)','linkDeep(ap, N)','linkMaybe(N, N)','linkMaybe(ap, N)',
          'keep(N)','keepNext(N)','keepA(V)','keepVar(V)','keepIn(N)','keepBoth(N)','rec(N, x)','recNext(N, x%3)','recLink(N, N, x)','recLink(ap, N, x)','recSwap(N, N, x)','recSwap(ap, N, x)','app(N, N)','app(ap, N)',
          'clos(N)','closNext(N)','send(ch, V)','sendNext(ch, N)','unlink(N)','move(N, N)','move(N, ap)','move(ap, N)','show(V)','addOver(N, N)','addOver(ap, N)','addTwo(N, N)','addTwo(N, ap)','keepH(H{n: N})','keepH(H{n: N, f: V})','keepHf(&H{f: V})','late(N)','defer keepNext(N)','twoDeep(N)','each(N.l)','each(two(N, N))','arr(&N.z)']
        call+=['steal()','hook(N)']*3  # what gets the root from elsewhere takes a child
        res=['next(N)','same(N)','either(N, N)','mk(N)','mk(N)','mkKept(N)','mkIn(N)','mkInKept(N)','mkNext(N)','add(N)','add(ap)','recRet(N, x%3)','either(ap, N)','addIn(N)','addIn(ap)','ring(N, N)']
        def fill(t):
            t=re.sub(r'\bN\b',lambda m:n(),t); return re.sub(r'\bV\b',lambda m:v(),t)
        def cl():
            if sl and R.random()<.4: return fill(R.choice([f'set({R.choice(sl)}, N)',f'keepFirst({R.choice(sl)})',f'{R.choice(sl)}[0] = N']))+' /*L*/'
            if mp and R.random()<.4: return fill(R.choice([f'setMap({R.choice(mp)}, N)',f'keepMap({R.choice(mp)})',f'{R.choice(mp)}[0] = N']))+' /*L*/'
            if hs and R.random()<.4: h=R.choice(hs); return fill(R.choice([f'{h}.n = N',f'{h}.f = V',f'put(&{h}.f, V)']))
            if R.random()<.28:
                if R.random()<.15:
                    x,y=new('q'),new('q'); s=f'/*L*/ {x}, {y} := mk2({n()}) /*R:{x}*/ /*R:{y}*/'; ns.extend([x,y]); return s
                if R.random()<.1:
                    x=new('h'); s=f'/*L*/ {x} := box({n()}) /*R:{x}*/'; hs.append(x); return s
                x=new('q'); f=fill(R.choice(res)); s=f'/*L*/ {x} := {f}'
                if re.match(r'mk|add',f): s+=f' /*R:{x}*/'
                s+=f'; if {x} == nil {{ {x} = {n()} }}'; ns.append(x); return s
            return '/*L*/ '+fill(R.choice(call))
        if calls and c<.55: s=cl()
        elif c<.88: s=R.choice(simple)()
        else: return R.choice([var,anyvar,load,phi])()
        if ':=' not in s and R.random()<.12: s=f'if x > {R.randint(0,8)} {{ {s} }}'
        return s
    for t in todo:
        if t=='rec': rec()
        elif t=='slice':
            x=new('s'); L.append(f'{x} := '+R.choice(['make([]*N, 2)',f'[]*N{{{n()}}}',f'[]*N{{{n()}, {n()}}}'])+f' /*O:{x}*/'); sl.append(x)
        elif t=='loop':
            x,y=new('u'),new('t'); L.append(f'{x} := {n()}'); ns.append(x); L.append(f'for i := range 2 {{')
            L.append(f'\t{y} := &N{{n: {R.choice([x,n()])}}} /*O:{y}*/'); ns.append(y)
            for _ in range(R.randint(0,2)): L.append('\t'+R.choice([f'{x}.a = {y}',f'{y}.a = {x}',f'gn = {y}',f'{x} = {y}',f'if i == 0 {{ {x} = {y} }}',f'link({n()}, {y})',f'link({y}, {x})',f'{x}.l = append({x}.l, {y}) /*P:{x}.l*/',f'ap.a = {y}.n',f'keepNext({y})',f'{y}.n = {y}']))
            ns.remove(y); L.append(f'\t_, _ = i, {y}\n\t}}')
        elif t=='map': x=new('m'); L.append(f'{x} := map[int]*N{{}} /*O:{x}*/'); mp.append(x); L.append(f'{x}[0] = {n()}')
        elif t=='h':
            x=new('h')
            if R.random()<.5: L.append(f'{x} := &H{{n: {n()}}} /*O:{x}*/')
            else: L.append(f'var {x}v H; {x} := &{x}v /*O:{x}*/'); L.append(f'{x}.n = {n()}')
            hs.append(x)
        else: L.append(op())
    if R.random()<.35: L.append(f'o1 = {v()}')
    use='; '.join(f'_ = {x}' for x in ns+sl+mp+hs+anys)
    return f'func f{k}(x int, a1, a2 *any, ap *N, ch chan any) (o1, o2 any) {{\n\t'+'\n\t'.join(L)+f'\n\t{use}\n\treturn o1, o2\n}}\n'
def write(d,funcs):
    lib=open(HERE+'/lib.go.txt').read(); rt=open(HERE+'/rt.go.txt').read()
    src=lib+'\n'+'\n'.join(funcs)
    names=re.findall(r'^func (f\d+)\(',src,re.M)
    tail='\nfunc main() {\n'+''.join(f'\tuse({n})\n' for n in names)+'}\n'
    useA='func use(f func(int, *any, *any, *N, chan any) (any, any)) { var a, b any; f(len(names), &a, &b, &N{}, make(chan any, 9)) }\n\nvar names []string\n'
    for s in ('an','run'): os.makedirs(f'{d}/{s}',exist_ok=True); open(f'{d}/{s}/go.mod','w').write('module m\n\ngo 1.24\n')
    out=[]
    for i,l in enumerate(src.split('\n'),1):
        l=re.sub(r'/\*L\*/',f'curLine = "{i}"; ' ,l) if l.lstrip().startswith('/*L*/') else l.replace('/*L*/','')
        l=re.sub(r'/\*C:([\w.]+)\*/',r'regC(\1); ',l)
        l=re.sub(r'/\*([ORP]):([\w.]+)\*/(;?)',lambda m:f'; reg{m[1]}("{i}", {m[2]}){m[3]}',l)
        out.append(l.replace(';  ;',';'))
    open(f'{d}/an/main.go','w').write(src+tail+useA)
    open(f'{d}/run/main.go','w').write('\n'.join(out)+'\nfunc main() {\n\tdefer out.Flush()\n'+''.join(f'\tfor _, x := range []int{{0, 1, 2, 5, 7, 9}} {{ try("{n}", x, {n}) }}\n' for n in names)+'}\n')
    open(f'{d}/run/rt.go','w').write(rt)
if __name__=='__main__':
    seed,N,d=int(sys.argv[1]),int(sys.argv[2]),sys.argv[3]
    write(d,[func(random.Random(seed*100000+k),k) for k in range(N)])
