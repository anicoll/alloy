import json,sys,math,random,statistics as st
f=sys.argv[1]; base=sys.argv[2]; metrics=sys.argv[3].split(',')
d=json.load(open(f)); runs=d['runs']
by={}
for r in runs: by.setdefault(r['config'],{})[r['pair']]=r['metrics']
random.seed(7)
def ci(xs):
    n=len(xs); lx=[math.log(x) for x in xs]
    m=st.mean(lx); s=st.stdev(lx); 
    import statistics
    t={9:2.262,11:2.201,14:2.145,19:2.093,29:2.045}.get(n-1,2.0)
    lo,hi=m-t*s/math.sqrt(n),m+t*s/math.sqrt(n)
    meds=sorted(st.median([random.choice(xs) for _ in xs]) for _ in range(5000))
    return math.exp(m),math.exp(lo),math.exp(hi),st.median(xs),meds[125],meds[4875]
print(f, d['environment']['pairs'],'pairs')
for c in by:
    if c==base: continue
    for m in metrics:
        if not by[base][0].get(m): continue
        xs=[by[c][p][m]/by[base][p][m] for p in by[base] if p in by[c] and by[base][p].get(m)]
        g,lo,hi,med,blo,bhi=ci(xs)
        print(f"{c:14s} {m:14s} geo={g:.3f} t95=[{lo:.3f},{hi:.3f}] median={med:.3f} boot95=[{blo:.3f},{bhi:.3f}] excl1={'Y' if hi<1 or lo>1 else 'N'}")
