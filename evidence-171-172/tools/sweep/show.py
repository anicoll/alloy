"""show.py WRONG.json KIND [n] [not-in.json]: the shortest wrong ones"""
import json,sys
ws=json.load(open(sys.argv[1])); n=int(sys.argv[3]) if len(sys.argv)>3 else 5
no={(w['seed'],w['f'],w['t']) for w in json.load(open(sys.argv[4]))} if len(sys.argv)>4 else set()
ws=[w for w in ws if sys.argv[2] in w['t'] and (w['seed'],w['f'],w['t']) not in no]
print(len(ws))
for w in ws[:n]: print(w['seed'],w['t'],'x=',w['x'],w['why'],w['kind'],w['scope'],[r.split('#')[-1].split('main.go')[-1] for r in w['roots']],w['id'].split('main.go')[-1]); print(w['body'])
