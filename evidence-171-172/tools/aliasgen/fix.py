import subprocess,json,os,sys,random
R='/home/claude/wt/reva'
mods=[]
for r in ('testdata','internal/reuse/testdata','bench'):
    for d,ds,fs in os.walk(f'{R}/{r}'):
        ds[:]=[x for x in ds if 'challenge172' not in x and x not in('holdout-v2','jsonparse','mutablecache')]
        if 'go.mod' in fs: mods.append(d)
random.Random(171).shuffle(mods)
print(len(mods),'modules')
own=[m for m in mods if 'ownership171' in m][:16]; oth=[m for m in mods if 'ownership171' not in m][:32]
new=tot=0;lost=0
def acc(g,m,f):
    p=subprocess.run([f'/tmp/reva5/bin/golife-{g}','reuse','-format','json',*f,'./...'],cwd=m,capture_output=True,text=True)
    try: return {(s['position'],s.get('kind','')) for s in (json.loads(p.stdout)['sites'] or []) if s['transformed']}
    except Exception: return None
bad=0
for m in own+oth:
    for f in (['-growth','-typed','-regions','-stack-filter=false'],['-growth','-typed','-regions']):
        a,b=acc('base',m,f),acc('head',m,f)
        if a is None or b is None:
            bad+=1; print('no report',m,f[-1],a is None,b is None); continue
        tot+=len(b); lost+=len(a-b)
        if b-a: new+=len(b-a); print('NEW',m,b-a)
print('modules',len(own+oth),'accepted head',tot,'new',new,'lost',lost,'noreport',bad)
