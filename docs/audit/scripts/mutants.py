"""Mutant catalogue for the issue #92 section 10 study.

Each mutant is a single textual replacement in one non-test source file of a
throwaway scratch checkout. `old` must occur exactly once. Mutants are never
applied to the audit worktree and are never committed.

fields: id, cls (issue #92 section 10 mutation class), file, old, new,
        tests (packages for the existing-suite stage), desc
"""

ANALYSER = "./internal/flow ./internal/effects ./internal/lifetime"
MODEL = "./internal/model/..."
NATIVE = "./pkg/nativeshadow ./internal/nativetransform"
REUSE = "./internal/reuse"


def ret(sig, body):
    return (sig, sig + "\n\t" + body)


def blocker(code):
    return ("func (tr *Trace) addBlocker(b Blocker) {\n",
            "func (tr *Trace) addBlocker(b Blocker) {\n\tif b.Code == \"%s\" {\n\t\treturn\n\t}\n" % code)


MUTANTS = []


def add(id, cls, file, pair, tests, desc):
    MUTANTS.append(dict(id=id, cls=cls, file=file, old=pair[0], new=pair[1], tests=tests, desc=desc))


T = "internal/flow/trace.go"
C = "internal/check/check.go"
add("M01", "remove an escape edge", T, blocker("store_escape"), ANALYSER, "drop the store_escape blocker (store of tracked value into global/param/untracked address)")
add("M02", "ignore a deferred access", T, blocker("deferred_use"), ANALYSER, "drop the deferred_use blocker")
add("M03", "treat unknown function as non-retaining", T, blocker("unmodelled_callee"), ANALYSER, "drop the unmodelled_callee blocker (call to function without body)")
add("M04", "remove an escape edge", T, blocker("interface_box"), ANALYSER, "drop the interface_box blocker")
add("M05", "remove an escape edge", T, blocker("store_to_map"), ANALYSER, "drop the store_to_map blocker")
add("M06", "remove an escape edge", T, blocker("channel_reference_transfer"), ANALYSER, "drop the channel_reference_transfer blocker (reference sent on a channel)")
add("M07", "treat unknown function as non-retaining", T, blocker("dynamic_call"), ANALYSER, "drop the dynamic_call blocker (interface/func-value call)")
add("M08", "remove an escape edge", T, blocker("closure_capture_escape"), ANALYSER, "drop the closure_capture_escape blocker")
add("M09", "remove an escape edge", T, blocker("append_may_replace"), ANALYSER, "drop the append_may_replace blocker")
add("M10", "ignore a surviving parent reference", C, ret("func parentAliasOK(g *flow.Graph, tr *flow.Trace) (bool, string) {", "return true, \"mutant\""), ANALYSER, "parentAliasOK always true")
add("M11", "accept a duplicate transfer", C, ("\t\tif n > 1 {", "\t\tif n > 1000 {"), ANALYSER, "unique_spawn_transfer tolerates repeated spawns of one value")
add("M12", "ignore a loop back edge", C, ("s.Instr.Block() != nil && flow.BlockInLoop(s.Instr.Block())", "false"), ANALYSER, "spawn_not_in_loop ignores spawns in loops")
add("M13", "ignore a deferred access", C, ("b.Code == \"deferred_use\" || b.Code == \"panic_escape\"", "false"), ANALYSER, "no_deferred_or_panic_use never fails")
add("M14", "ignore a loop back edge", C, ("\t\tif reachableAccessAfter(b) {", "\t\tif false {"), ANALYSER, "release point ignores accesses reachable after the chosen block")
add("M15", "retire early", C, ("if orderInBlock(b, a.Instr) > orderInBlock(b, last.Instr) {", "if orderInBlock(b, a.Instr) < orderInBlock(b, last.Instr) {"), ANALYSER, "release after the FIRST tracked access in a block instead of the last")
add("M16", "ignore a loop back edge", C, ("add(cond(\"not_in_loop\", !site.InLoop,", "add(cond(\"not_in_loop\", true,"), ANALYSER, "not_in_loop condition always satisfied")
add("M17", "weaken dominance", C, ret("func dominates(a, b *ssa.BasicBlock) bool {", "return a != nil && b != nil"), ANALYSER, "every block dominates every block")
add("M18", "accept an early WaitGroup completion", C, ret("func doneAfterAllAccesses(g *flow.Graph, tr *flow.Trace, fn *ssa.Function, d ssa.Instruction, accessFuncs map[*ssa.Function]bool) (string, bool) {", "return \"\", false"), ANALYSER, "a WaitGroup Done is always taken as after all child accesses")
add("M19", "ignore a loop back edge", "internal/flow/flow.go", ret("func blockInLoop(b *ssa.BasicBlock) bool {", "return false"), ANALYSER, "no block is ever in a loop")
add("M20", "treat unknown function as non-retaining", "internal/effects/effects.go", ("\t\t\tif cs == nil || !cs.Known {\n\t\t\t\tps.Retained = true", "\t\t\tif false {\n\t\t\t\tps.Retained = true"), ANALYSER, "callee without a known summary does not retain its parameters")
add("M21", "remove an escape edge", "internal/effects/effects.go", ("\t\t\tif cs.RetainedParam(e.ArgIndex) {\n\t\t\t\tps.Retained = true\n\t\t\t}\n\t\t\tif cs.SpawnedParam", "\t\t\tif false {\n\t\t\t\tps.Retained = true\n\t\t\t}\n\t\t\tif cs.SpawnedParam"), ANALYSER, "retention by a callee is not propagated to the caller's parameter")
add("M22", "remove an escape edge", "internal/effects/effects.go", ("\t\tif len(tr.Captures) > 0 {\n\t\t\tps.Captured = true", "\t\tif false {\n\t\t\tps.Captured = true"), ANALYSER, "closure capture of a parameter is not retention")
M = "internal/model/machine_ops.go"
add("M23", "model checker misses use after release", M, ("\tif id.obj.State != StateLive {\n\t\tm.record(\"use_after_free\"", "\tif false {\n\t\tm.record(\"use_after_free\""), MODEL, "model: access to a released object is not a violation")
add("M24", "model checker misses surviving alias", M, ("\tif obj.Aliases > 1 {", "\tif false {"), MODEL, "model: release with surviving aliases is not a violation")
add("M25", "model checker misses outstanding borrow", M, ("\tif obj.Borrows > 0 {", "\tif false {"), MODEL, "model: release with outstanding borrows is not a violation")
add("M26", "accept an early WaitGroup completion (model)", "internal/model/machine.go", ("\t\treturn ok && g.Counter > 0", "\t\treturn false && ok && g.Counter > 0"), MODEL, "model: Wait never blocks, so a join does not order anything")
add("M27", "native misses use after free", "pkg/nativeshadow/nativeshadow.go", ("\tif a.State == StateReleased {\n\t\teventKind = \"access_after_release\"", "\tif false {\n\t\teventKind = \"access_after_release\""), NATIVE, "native: access after release is recorded as a plain access")
add("M28", "native misses unsynchronised release", "pkg/nativeshadow/hb.go", ("\t\tif a.g != g && !c.covers(a.g, a.at) {", "\t\tif false {"), NATIVE, "native: release ordering against other goroutines is never checked")
add("M29", "native drops accesses", "pkg/nativeshadow/nativeshadow.go", ret("func (tr *Tracker) Load(id int, pos string) {", "return"), NATIVE, "native: loads are not recorded")
R = "internal/reuse/reuse.go"
add("M30", "skip zero initialisation", R, ("\t\t\t\t\tif !p.elide {", "\t\t\t\t\tif false {"), REUSE, "reuse: never zero the reused buffer")
add("M31", "elide zeroing wrongly", R, ret("func overwritesAll(info *types.Info, stmt ast.Stmt, v types.Object, length ast.Expr, text func(ast.Node) string) bool {", "return true"), REUSE, "reuse: any following statement is treated as overwriting the whole buffer")
add("M32", "remove a required pointer-clearing operation", R.replace("reuse.go", "typed.go"), ("fmt.Fprintf(&b, \"clear(%s[:%s])\\n%s = 0\\n\", buf, used, used)", "fmt.Fprintf(&b, \"_ = %s\\n_ = %s\\n%s = 0\\n\", buf, used, used)"), REUSE, "typed slice reuse: stale elements (and their pointers) are not cleared before reuse")
add("M33", "remove capacity preservation / bound", R.replace("reuse.go", "growth.go"), ("reset := fmt.Sprintf(\"if cap(%s) > %s {\\n%s = nil\\n}\\n%s = %s[:0]\", name, constName, name, name, name)", "_ = constName\n\t\treset := fmt.Sprintf(\"%s = %s[:0]\", name, name)"), REUSE, "growth reuse: the buffer is never dropped when it exceeds the retention bound (unbounded retention)")
add("M34", "skip zero initialisation (typed record)", R.replace("reuse.go", "typed.go"), ("\t\tif a.opts.TypedSeed != SeedNoReset {", "\t\tif false {"), REUSE, "typed record reuse: the reset-by-assignment of the record is never emitted")
