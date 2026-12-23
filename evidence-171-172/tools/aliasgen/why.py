import json,subprocess,sys,collections
g,d=sys.argv[1:3]
o=subprocess.run([g,'reuse','-format','json','-growth','-typed','-regions','-stack-filter=false','.'],cwd=d,capture_output=True,text=True).stdout
k=json.load(open(d+'/../kinds.json')); c=collections.defaultdict(collections.Counter)
import re
for s in json.loads(o)['sites']:
    if s['var'] in('b0','b1','b2','g','r') and not(k.get(s['function'])!='typed' and s.get('kind','').startswith('typed')):
        r='OK' if s['transformed'] else re.sub(r'\S*main.go\S*|f\d+(h\d+)?|runf?\d+|[bv]\d+','_',str(s.get('reason')))[:110]
        c[k.get(s['function'])][r]+=1
for a in c:
    print(a); [print('  ',n,r) for r,n in c[a].most_common(14)]
