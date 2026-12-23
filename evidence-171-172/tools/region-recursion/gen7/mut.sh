#!/bin/bash
# mutation check of the fixes: each mutant must fail a package test
cd /tmp/reva5/wt/head; git checkout -q -- .
m() { # name file python-replace-old new pkgs
python3 - "$2" "$3" "$4" <<'P' || { echo "$1: NOT APPLIED"; return; }
import sys
f,a,b=sys.argv[1:]; t=open(f).read()
if t.count(a)!=1: sys.exit(1)
open(f,'w').write(t.replace(a,b))
P
o=$(go test -count=1 -p 2 $5 2>&1); if [ $? -eq 0 ]; then echo "$1: SURVIVED ($5)"; else echo "$1: killed: $(echo "$o" | grep -E '^\s*--- FAIL|build failed' | head -3 | tr -s ' ' | tr '\n' ';')"; fi
git checkout -q -- .; }
m finalizeStores internal/flow/trace.go 'if CarriesStorage(st.v.Type()) && !g.onlyFollowed(tr, st.ins.Addr) {' 'if false {' "./internal/flow ./internal/effects ./internal/iterlife ./internal/region"
m strayStores internal/ownership/ownership.go 'for _, st := range s.strayStores(deep, local) {' 'for _, st := range s.strayStores() {' "./internal/ownership/..."
m iterlife_load internal/iterlife/iterlife.go 'case n > 0:' 'case n > 99:' "./internal/iterlife"
m iterlife_secondcheck internal/iterlife/iterlife.go 'case !a.holdsReferences():' 'case false:' "./internal/iterlife"
m iterlife_copy internal/iterlife/iterlife.go 'eff.Read && a.set[x] > 0 &&' 'false &&' "./internal/iterlife"
m effects_loads internal/effects/effects.go 'if n := tr.Loads(r.Value); n > sum' 'if n := 0; n > sum' "./internal/effects ./internal/iterlife"
m effects_addresult internal/effects/effects.go 'tr.AddResult(e.Value, rv, cs.ResultLoads(r, e.ArgIndex))' '_ = rv' "./internal/effects ./internal/iterlife"
m loads_mayhold internal/flow/loads.go 'if v == st.ins.Addr || mayHold(v.Type(), st.v.Type()) {' 'if v == st.ins.Addr {' "./internal/flow ./internal/effects ./internal/iterlife"
m region_unknownStores internal/region/pointsto.go '	fa.unknownStores()
	fa.recordUses()' '	fa.recordUses()' "./internal/region"
m region_holds internal/region/pointsto.go 'for _, ai := range fi.holds[idx] {' 'for _, ai := range fi.holds[-1] {' "./internal/region"
m region_heldStores internal/region/pointsto.go 'if j != i && fi.heldStores[k] {' 'if false {' "./internal/region"
m region_confine internal/region/regions.go 'if !ok || !intersects(reach(set), members) {' 'if !ok || !intersects(set, members) {' "./internal/region"
m region_other internal/region/pointsto.go 'if len(out) > 0 && !fi.other[idx] {' 'if len(out) > 0 {' "./internal/region"
m region_escparam internal/region/pointsto.go '			for _, e := range n.esc {
				fa.escapeParam(b, ' '			for _, e := range n.esc[:0] {
				fa.escapeParam(b, ' "./internal/region"
m region_reachAs internal/region/pointsto.go 'out.addAll(reachAs(fa.get(c.Args[ai]), typ))' '' "./internal/region"
m region_heldunknown internal/region/pointsto.go 'out.add(fa.external("held", "memory reached through a call'"'"'s result", nil))' '' "./internal/region"
m testbuild internal/loopown/loopown.go 'if d.Authorised() {
		a.inTestBuild' 'if false {
		a.inTestBuild' "./internal/loopown"
m retypes internal/ownership/loaded.go 'retypes(u.Instr) &&' 'false &&' "./internal/ownership/..."
