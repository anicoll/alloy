"""xpkg.py DIR: move the library and all helpers of a Cell program into package fz/p (dot import)."""
import re, sys, os
d = sys.argv[1]; t = open(d + '/main.go').read()
t = re.sub(r'\b(mkB|mkS|ref|first|pick|deref|gB|gPS|gPB|fill|remake)\b', lambda m: m[1][0].upper() + m[1][1:], t)
t = re.sub(r'\bf(\d+h\d+)\b', r'F\1', t)
t = re.sub(r'\.(n|b|p|a|q|x|l|m|v|z|next|end)\b', lambda m: '.' + m[1][0].upper() + m[1][1:], t)
t = re.sub(r'\b(n|b|p|a|q|l|m|z|next): ', lambda m: m[1][0].upper() + m[1][1:] + ': ', t)
t = re.sub(r'^(\t)(n|b|p|a|q|x|l|m|next)( +[^ :=(]+)$', lambda m: m[1] + m[2][0].upper() + m[2][1:] + m[3], t, flags=re.M)
t = t.replace('struct{ v T }', 'struct{ V T }').replace('struct{ a, b ', 'struct{ A, B ').replace('\tz, n int', '\tZ, N int').replace('func (h *H) end(', 'func (h *H) End(')
i = re.search(r'^func (F0h0|f0)\(', t, re.M).start()
lib, rest = t[:i], t[i:]
parts = re.findall(r'^func .*?^}\n|^func run\d+.*?\n', rest, re.M | re.S)
helpers = [p for p in parts if re.match(r'func F\d+h', p)]; mains = [p for p in parts if not re.match(r'func F\d+h', p)]
os.makedirs(d + '/p', exist_ok=True)
open(d + '/p/p.go', 'w').write(lib.replace('package main', 'package p', 1) + '\n'.join(helpers))
open(d + '/main.go', 'w').write('package main\n\nimport . "fz/p"\n\n' + '\n'.join(mains))
