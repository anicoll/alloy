"""oracle.py BIN SEED0 FILES N WORK: reuse by hand exactly the sites that the region analysis alone puts in an eligible cohort."""
import json,os,re,subprocess,sys,collections,shutil
from concurrent.futures import ThreadPoolExecutor
b,s0,nf,n,work=os.path.abspath(sys.argv[1]),int(sys.argv[2]),int(sys.argv[3]),sys.argv[4],os.path.abspath(sys.argv[5])
env=dict(os.environ,GOFLAGS='-p=1 -mod=mod',GOMAXPROCS='2',GOWORK='off')
def ex(d,name):
    p=subprocess.run(['go','build','-o','x.exe','.'],cwd=d,env=env,capture_output=True,text=True)
    if p.returncode: return None,p.stderr[:800]
    p=subprocess.run(['./x.exe'],cwd=d,capture_output=True,text=True,timeout=60); os.unlink(d+'/x.exe')
    return {l.split(' ',1)[0]:l for l in p.stdout.splitlines()},''
def one(seed):
    c=collections.Counter(); out=[]; d=f'{work}/p{seed}'
    subprocess.run([sys.executable,os.path.dirname(os.path.abspath(__file__))+'/gen/gen.py',str(seed),n,d],check=True)
    try: p=subprocess.run([b,'regions','-format','json','.'],cwd=d+'/orig',env=env,capture_output=True,text=True,timeout=400)
    except subprocess.TimeoutExpired: return c,[f'{seed} TIMEOUT']
    rep=json.loads(p.stdout); src=open(d+'/orig/main.go').read().split('\n'); fn={}; cur=''
    for i,l in enumerate(src):
        m=re.match(r'func (?:\([^)]*\) )?(\w+)',l)
        if m: cur=m[1]
        fn[i]=cur
    ex_,sites=[],set()
    for p in rep['regions']:
        el=p['properties'].get('transformation_eligibility') or p['properties'].get('eligibility') or list(p['properties'].values())[-1]
        if p['kind']!='iteration_cohort' or not el.startswith('eligible'): continue
        c['cohorts']+=1
        for m in p['members']:
            i=int(m['position'].split(':')[-2])-1; q=re.match(r'(\s*)(b\d) := make\(\[\]byte, (.*)\)$',src[i])
            if q and re.fullmatch(r'f\d+',fn[i]): sites.add(i)
            else: c['other sites']+=1
    for i in sites:
        q=re.match(r'(\s*)(b\d) := make\(\[\]byte, (.*)\)$',src[i]); k=f'zk{i}'
        src[i]=f'{q[1]}{q[2]} := remake(&{k}, {q[3]})'; ex_.append(f'var {k} []byte')
    c['reused']+=len(sites)
    os.makedirs(d+'/part',exist_ok=True); shutil.copy(d+'/orig/go.mod',d+'/part/go.mod'); open(d+'/part/main.go','w').write('\n'.join(src+ex_)+'\n')
    a,e1=ex(d+'/orig','o'); f,e2=ex(d+'/part','p')
    if a is None or f is None: return c,[f'{seed} BUILD {e1}{e2}']
    fs={fn[i][1:] for i in sites}; c['funcs']+=len(a); c['funcs reused']+=len(fs)
    for k in a:
        if a[k]!=f.get(k): out.append(f'{seed} f{k} DIFF'); c['diff']+=1
    if not out: shutil.rmtree(d)
    return c,out
os.makedirs(work,exist_ok=True); t=collections.Counter()
with ThreadPoolExecutor(int(os.environ.get('J','2'))) as exr:
    for c,o in exr.map(one,range(s0,s0+nf)):
        t+=c
        for x in o: print(x,flush=True)
print(dict(t))
