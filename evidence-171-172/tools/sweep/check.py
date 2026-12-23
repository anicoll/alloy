"""check.py WORK SEED0 PACKAGES N BIN...: runs N generated functions in each package and compares what is reachable with the reports of each BIN"""
import sys,json,subprocess,os,re,collections,shutil
from concurrent.futures import ThreadPoolExecutor
HERE=os.path.dirname(os.path.abspath(__file__)); sys.path.insert(0,HERE)
work,s0,np,N=os.path.abspath(sys.argv[1]),int(sys.argv[2]),int(sys.argv[3]),sys.argv[4]; bins=[os.path.abspath(b) for b in sys.argv[5:]]
def regions(b,d):
    q=subprocess.run([b,'regions','-format','json','.'],cwd=d,capture_output=True,text=True)
    if not q.stdout: print(b,q.stderr[:400]); sys.exit(1)
    R=collections.defaultdict(list)
    for p in json.loads(q.stdout)['regions']:
        f=p['function'].split('.')[-1]
        if not re.fullmatch(r'f\d+',f): continue
        k={}
        for m in p['members']:
            t={'call_result':'r','call_child':'c','append':'p'}.get(m['kind'],'o'); l=re.findall(r'main\.go:(\d+)',m['position'])
            if m['object'].startswith(('child reach','fresh','slice back')) or t=='o': k[l[-1]+t]=k.get(l[-1]+t) or m['role']=='root'
        R[f].append((k,p))
    return R
def judge(k,p,fc):
    """kinds of wrong claims of region p in one run"""
    bad={}
    pr=p['properties']; clo=pr['ownership_closure']=='proven'; safe=pr['lifetime_safety']!='unknown'; scope=p['lifetime']['scope']
    if not clo and not safe: return bad
    st=[]
    for ks in fc['Objs']:
        r=[k[x] for x in ks if x in k]; st.append(None if not r else any(r))
    refs=fc['Refs']
    def entries(start,thru):
        seen,out,due=set(),{},[(s,()) for s in start]
        while due:
            o,w=due.pop()
            if o in seen: continue
            seen.add(o)
            if st[o] is None: due+=[(x,w+(o,)) for x in refs[o]]
            else: out[o]=w
        return out
    def reach(o):
        seen=set(); due=[o]
        while due:
            x=due.pop()
            if x not in seen: seen.add(x); due+=refs[x]
        return seen
    roots=[i for i,s in enumerate(st) if s]; nr=sum(1 for x in k.values() if x)
    ents={h:entries(s,0) for h,s in fc['Ext'].items()}
    named=lambda h: 'parameter '+h if h[0]=='a' else 'global m.'+h
    also=lambda h: [h] if fc['X']!=7 or h not in('a1','a2') else ['a1','a2']  # one variable
    docd={h for h in ents if any(re.search('('+'|'.join(re.escape(named(o)) for o in also(h))+')'+r'( \(via variable cell\))?$',a['detail']) for a in p.get('external_aliases') or [] if not a.get('child'))}
    held={h for h,e in ents.items() if any(st[o] for o in e)}
    for h,e in ents.items():
        for o in e:
            if clo and st[o] is False:
                bad['(documented) the same variable holds the root' if h in docd else 'child, same holder as root' if h in held else 'child']=(h,fc['Objs'][o])
            if clo and st[o] and nr>1 and p['kind']!='iteration_cohort':
                r=reach(o)
                if any(x not in r for x in roots): bad['no cycle']=(h,fc['Objs'][o])
            if safe and scope in ('function','iteration'): bad['scope function']=(h,fc['Objs'][o])
            if safe and scope=='returned_aggregate' and not h.startswith('ret'): bad['scope returned']=(h,fc['Objs'][o])
    if clo:
        for i,s in enumerate(st):
            if s is None and any(x[-1]!='c' for x in fc['Objs'][i]):
                for o in entries([i],0):
                    if st[o] is False and i in alive(fc): bad.setdefault('other object',(fc['Objs'][i],fc['Objs'][o]))
    return bad
def alive(fc):
    seen=set(); due=[o for s in fc['Ext'].values() for o in s]
    while due:
        x=due.pop()
        if x not in seen: seen.add(x); due+=fc['Refs'][x]
    return seen
def one(seed):
    d=f'{work}/p{seed}'; shutil.rmtree(d,ignore_errors=True)
    subprocess.run([sys.executable,HERE+'/gen.py',str(seed),N,d],check=True)
    q=subprocess.run(['go','build','-o','../r.exe','.'],cwd=d+'/run',capture_output=True,text=True)
    if q.returncode: print(q.stderr[:1500]); os._exit(1)
    facts=[json.loads(l) for l in subprocess.run([d+'/r.exe'],capture_output=True,text=True,check=True).stdout.splitlines()]
    os.unlink(d+'/r.exe')
    src=open(d+'/an/main.go').read(); body={m[1]:m[0] for m in re.finditer(r'^func (f\d+)\(.*?^}\n',src,re.M|re.S)}
    res={}
    for b in bins:
        R=regions(b,d+'/an'); c=collections.Counter(); w=[]; found={}
        c['functions run']=len({f['F'] for f in facts})
        for f,ps in R.items():
            for _,p in ps:
                if len(p['members'])>1: c['regions']+=1; c['proven']+=p['properties']['ownership_closure']=='proven'; c['safe']+=p['properties']['lifetime_safety']!='unknown'
        for fc in facts:
            for i,(k,p) in enumerate(R.get(fc['F'],())):
                for t,why in judge(k,p,fc).items(): found.setdefault((fc['F'],i,t),(fc['X'],why))
        for (f,i,t),(x,why) in found.items():
            k,p=R[f][i]; c[('' if t[0]=='(' else 'WRONG ')+t]+=1; w.append(dict(seed=seed,f=f,t=t,x=x,why=why,id=p['id'],roots=p['roots'],lines=len(body[f].split('\n')),body=body[f],kind=p['kind'],scope=p['lifetime']['scope']))
        c['WRONG functions']=len({f for f,_,t in found if t[0]!='('})
        res[b]=(c,w)
    return res
tot={b:collections.Counter() for b in bins}; al={b:[] for b in bins}
with ThreadPoolExecutor(int(os.environ.get('J','3'))) as ex:
    for r in ex.map(one,range(s0,s0+np)):
        for b,(c,w) in r.items(): tot[b]+=c; al[b]+=w
for b in bins:
    n=os.path.basename(b); print('==',n); [print(f'{v:7} {k}') for k,v in sorted(tot[b].items())]
    json.dump(sorted(al[b],key=lambda w:w['lines']),open(f'{work}/wrong-{n}.json','w'),indent=1)
