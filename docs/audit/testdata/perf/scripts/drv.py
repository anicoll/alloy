import subprocess,random,re,json,sys
B=sys.argv[1]; random.seed(3); PAIRS=15
def dur(s):
    m=re.match(r'([\d.]+)(µs|ms|s)$',s); v=float(m.group(1)); return v*{'µs':1e-3,'ms':1,'s':1000}[m.group(2)]
cases={
 'append-concat':{'stock':[B+'/ag','-workload=concat','-n=200000'],'hand':[B+'/ag','-workload=concat','-n=200000','-mode=hand'],'alloy':[B+'/agalloy','-workload=concat','-n=200000']},
 'append-logline':{'stock':[B+'/ag','-workload=logline','-n=200000'],'hand':[B+'/ag','-workload=logline','-n=200000','-mode=hand'],'alloy':[B+'/agalloy','-workload=logline','-n=200000']},
 'slots-uniform':{'stock':[B+'/sc','-workload=uniform','-n=2000000'],'hand':[B+'/sc','-workload=uniform','-n=2000000','-mode=hand'],'alloy':[B+'/scalloy','-workload=uniform','-n=2000000']},
 'slots-readheavy':{'stock':[B+'/sc','-workload=readheavy','-n=2000000'],'hand':[B+'/sc','-workload=readheavy','-n=2000000','-mode=hand'],'alloy':[B+'/scalloy','-workload=readheavy','-n=2000000']},
 'slots-mapcache(untouched control)':{'stock':[B+'/sc','-workload=mapcache','-n=2000000'],'alloy':[B+'/scalloy','-workload=mapcache','-n=2000000']},
}
out={}
for name,cfgs in cases.items():
    rows=[]
    for p in range(PAIRS):
        order=list(cfgs); random.shuffle(order); row={}
        for c in order:
            o=subprocess.run(cfgs[c],capture_output=True,text=True).stdout
            toks=o.split()
            t=[x for x in toks if re.match(r'^[\d.]+(µs|ms|s)$',x)]
            ck=re.search(r'checksum=(\d+)',o).group(1)
            row[c]={'wall_ms':dur(t[0]),'checksum':ck,'raw':o.strip()}
        assert len({v['checksum'] for v in row.values()})==1,row
        rows.append(row)
    out[name]=rows
json.dump(out,open('/dev/stdout','w'))
