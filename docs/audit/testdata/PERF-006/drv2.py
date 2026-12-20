import subprocess,random,re,math,statistics as st,sys,json
B=sys.argv[1]; random.seed(5)
cfg={'mutablecache stock(map)':[B+'/mc','-mode=stock','-n=200000'],'mutablecache hand(array)':[B+'/mc','-mode=hand-reuse','-n=200000'],
     'slotcache-mapcache stock(map)':[B+'/sc','-workload=mapcache','-n=2000000'],'slotcache-mapcache hand(map)':[B+'/sc','-workload=mapcache','-n=2000000','-mode=hand']}
rows=[]
for p in range(15):
    o=list(cfg); random.shuffle(o); r={}
    for c in o:
        out=subprocess.run(cfg[c],capture_output=True,text=True).stdout
        m=re.search(r'([\d.]+)(µs|ms|s)\b',out); r[c]=float(m.group(1))*{'µs':1e-3,'ms':1,'s':1000}[m.group(2)]
        r.setdefault('_raw',{})[c]=out.strip()
    rows.append(r)
json.dump(rows,open(sys.argv[2],'w'))
def ci(a,b):
    xs=[math.log(r[b]/r[a]) for r in rows]; m=st.mean(xs); h=2.145*st.stdev(xs)/math.sqrt(len(xs)); return math.exp(m),math.exp(m-h),math.exp(m+h)
print('mutablecache hand/stock wall ratio',ci('mutablecache stock(map)','mutablecache hand(array)'))
print('mapcache hand-over-map/stock wall ratio',ci('slotcache-mapcache stock(map)','slotcache-mapcache hand(map)'))
