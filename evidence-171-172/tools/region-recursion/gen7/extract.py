#!/usr/bin/env python3
"""extract.py PROGDIR K OUT [orig|forced]: one function with its helpers and the library."""
import re, sys, os
d, k, out = sys.argv[1], int(sys.argv[2]), sys.argv[3]
t = open(f'{d}/{sys.argv[4] if len(sys.argv) > 4 else "orig"}/main.go').read()
i = re.search(r'^func (?:\([^)]*\) )?f0(h0)?\(', t, re.M).start()
lib = t[:i]
parts = re.findall(r'^func (?:\([^)]*\) )?f%d(?:h\d+)?\(.*?^}\n' % k, t, re.M | re.S)
os.makedirs(out, exist_ok=True)
open(out + '/go.mod', 'w').write('module fz\n\ngo 1.24\n')
open(out + '/main.go', 'w').write(lib + '\n'.join(parts) + f'\nfunc main() {{ run{k}() }}\nfunc run{k}() {{ h := &H{{z: 6, n: 5}}; defer h.end({k}); f{k}(h) }}\n')
