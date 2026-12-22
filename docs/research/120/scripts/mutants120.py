"""Issue #120 mutant catalogue: the areas the #92 study did not mutate.

Join analysis, native allocation-generation identity and frontend
`Unsupported` handling, plus the transformer areas named in the #120
guidance (region sizing, slot replacement, growth reset, trusted
contracts). Each mutant is one textual replacement that must match exactly
once in a non-test file of a throwaway worktree. Nothing mutated is ever
committed. Run with run_mutants120.py.

fields: id, area, file, old, new, stage1 (packages), desc
"""

ANALYSER = "./internal/check ./internal/flow ./internal/effects ./internal/lifetime"
NATIVE = "./pkg/nativeshadow ./internal/nativetransform"
MODEL = "./internal/model/... ./internal/lifetime"
REUSE = "./internal/reuse"

MUTANTS = []


def add(id, area, file, old, new, stage1, desc):
    MUTANTS.append(dict(id=id, area=area, file=file, old=old, new=new, stage1=stage1, desc=desc))


CHECK = "internal/check/check.go"
add("M35", "join analysis", CHECK,
    "\t\t\t\t\t\t}\n\t\t\t\t\t\tif !commonHasArg(c, wgParam) || fn != s.Callee {\n\t\t\t\t\t\t\treturn fail(\"completion signal (*sync.WaitGroup).Done at",
    "\t\t\t\t\t\t}\n\t\t\t\t\t\tif false {\n\t\t\t\t\t\t\treturn fail(\"completion signal (*sync.WaitGroup).Done at",
    ANALYSER, "a WaitGroup Done executed outside the spawned child is accepted as the child's completion signal")
add("M36", "join analysis", CHECK,
    "\t\t\t\t\tif isWGCall(c, \"Wait\") {\n\t\t\t\t\t\tif !commonHasArg(c, wgVal) {",
    "\t\t\t\t\tif isWGCall(c, \"Wait\") {\n\t\t\t\t\t\tif false {",
    ANALYSER, "a Wait on a different group is accepted as joining the spawned group")
add("M37", "join analysis (native)", "pkg/nativeshadow/hb.go",
    "func (c vclock) covers(g, at int) bool { return c[g] >= at }",
    "func (c vclock) covers(g, at int) bool { return true }",
    NATIVE, "native happens-before: every event is taken as ordered before every other, so an unjoined access is never reported")

add("M38", "native generation identity", "pkg/nativeshadow/region_api.go",
    "\ttr.endGeneration(r, pos)\n\tr.Gen++",
    "\ttr.endGeneration(r, pos)",
    NATIVE, "a region reset does not advance the region generation")
add("M39", "native generation identity", "pkg/nativeshadow/slot_api.go",
    "\ts.gen++\n",
    "\n",
    NATIVE, "a slot replacement does not advance the slot generation")
add("M40", "native generation identity", "pkg/nativeshadow/registry.go",
    "\t\tGen:   r.nextID,",
    "\t\tGen:   0,",
    NATIVE, "every tracked allocation gets generation 0, so generations cannot be told apart")
add("M41", "native generation identity", "pkg/nativeshadow/append_api.go",
    "\ttr.releaseAs(id.ID, pos, \"generation_retire\")",
    "\t_ = pos",
    NATIVE, "retiring an append generation records nothing, so a later access through an old header is not an access after release")

add("M42", "frontend Unsupported", "internal/model/frontend/frontend.go",
    "func (t *translator) addUnsupported(msg string) {\n",
    "func (t *translator) addUnsupported(msg string) {\n\treturn\n",
    MODEL, "the model frontend drops every unsupported construct silently")
add("M43", "frontend Unsupported", "internal/model/frontend/frontend.go",
    "\t\tt.addUnsupported(fmt.Sprintf(\"%s: unsupported instruction %T\", ft.fn.Name(), instr))",
    "\t\t_ = instr",
    MODEL, "an SSA instruction the frontend cannot translate is skipped without a record")
add("M44", "frontend Unsupported", "internal/lifetime/modelcheck.go",
    "\t\tcase relevantUnsupported(site):",
    "\t\tcase relevantUnsupported(site) && false:",
    MODEL, "a site whose allocating or release function has an unsupported construct can still be reported as model-checked")
add("M45", "frontend Unsupported (native)", "internal/nativetransform/transform.go",
    "\tunobserved := unobservedGaps(src, opts.Filename)",
    "\tvar unobserved []string",
    NATIVE, "statements the native walker leaves uninstrumented are not reported as coverage gaps")

R = "internal/reuse/reuse.go"
add("M46", "region storage sizing", R,
    "\"if %s+%s > %s {\\n%s = make([]byte, %s)\\n} else {\\n\", off, mName, constName, id.Name, nName)",
    "\"if %s+%s > 2*%s {\\n%s = make([]byte, %s)\\n} else {\\n\", off, mName, constName, id.Name, nName)",
    REUSE, "region slab: the per-iteration bound that keeps a cohort within -max-retain is doubled")
add("M47", "growth capacity and zeroing", "internal/reuse/growth.go",
    "func (a *analyzer) growthPlanEligible(fset *token.FileSet, appends []*ast.AssignStmt) string {\n",
    "func (a *analyzer) growthPlanEligible(fset *token.FileSet, appends []*ast.AssignStmt) string {\n\treturn \"\"\n",
    REUSE, "growth: the append analysis verdict is ignored")
add("M48", "external contract assumptions", R,
    "\t\t\tif impl := a.retainingImplementer(depth); impl != \"\" && a.opts.FaultSeed != FaultTrustIOImplementers {\n\t\t\t\treturn \"io no-retain contract is not assumed: \" + impl + \" may retain the buffer\"\n\t\t\t}\n\t\t\ta.trusted++\n\t\t\treturn \"\"\n\t\tcase",
    "\t\t\ta.trusted++\n\t\t\treturn \"\"\n\t\tcase",
    REUSE, "-trust-io-contract: an implementation in the program that keeps the buffer no longer stops the assumption")
add("M49", "cross-function release placement", "internal/effects/effects.go",
    "\t\t\tif cs == nil || !cs.Known {\n\t\t\t\tps.Retained = true",
    "\t\t\tif cs == nil {\n\t\t\t\tps.Retained = true",
    ANALYSER, "a callee whose summary is not known (for example one cut off by a limit) is treated as known not to retain")
add("M50", "region storage sizing", R,
    "if cap(%s) < %s+%s {\\n%s := 2 * cap(%s)",
    "if cap(%s) < 0*%s+%s {\\n%s := 2 * cap(%s)",
    REUSE, "region slab: the growth check ignores what earlier members already carved, so a member can run past the slab's capacity")
