Independent verification: PR #109 round 4 (fix/reuse-rewrite, head f7dc129), cluster reuse-rewrite-r4

| Finding | Verdict |
|---|---|
| RT-002 dynamic recursion | NOT FIXED (new false accepts through the "last-use window" exception: 101 MiB retained at depth 100 vs 0 stock) |
| TR-002 per-file constant | VERIFIED (all earlier attacks identical; TestAuditFixturesKeepBehaviour and ./internal/reuse pass) |
| OWN-002/TR-001, ST-005, FM-001, FM-002, TR-003, TR-005 | VERIFIED (att/, work/ rerun and internal/reuse tests pass at head) |

## Reruns
All 77 earlier attack programs (att, att2, att3, att5: every RT-002 and TR-002 shape, including closure_wrapper, embed_iface, chan_driven, reflect_method, helper_dyn with dotless module) are RESULT: identical at f7dc129 (heap 0 at depth 100, same as stock). `go test -p 1 ./internal/reuse` passes.

## New defect: RT-002 window exception is unsound (attacks in /tmp/claude-1000/s/448568386658/scratchpad/v/att6)
windowNodes excepts the statements strictly between the allocation and the "last use", where the last use is the last top-level statement that mentions anything DERIVED from the buffer. "Derived" over-approximates: any variable assigned from an expression mentioning the buffer (n := len(buf), b := int(buf[i]), p := buf[10:], x := buf then x = nil). Such a variable keeps the "last use" late even though the buffer itself is dead (Go liveness frees it). Calls in the excepted region (including dynamic ones) are never proved, but the stock program does NOT keep the buffer live across them, so the rewrite adds one retained buffer per active frame.

Minimal reproducer (att6/derived_len):
    for i := 0; i < 2; i++ {
        buf := make([]byte, 1<<20)
        use(buf)
        n := len(buf)
        if depth > 0 && i == 0 { f(depth - 1) }   // f is a func var that calls walk
        ...measure at depth 0...
        sum += n
    }
golife: TRANSFORMED main.go:36:14 in walk (buf). Output: stock "heap MiB at deepest point: 0", rewritten "101".
Same result (0 vs 101) for: derived_byte (b := int(buf[4096]); re-entry via a static helper that calls the func var), alias_reassign (x := buf; x = nil), alias_before_call (p := buf[10:]; len(p)), nested_loop_lastuse (derived scalar used in a later nested loop), panic_recover (re-entry inside a recovered closure).
Fix direction: take last use from uses of the buffer variable itself plus aliases whose value can still point into it (e.g. an actual liveness/SSA analysis), or do not except any statement whose call is not proved; at minimum do not treat scalar-typed derived variables (len, element values) as aliases and do not carry derivation through reassigned variables.

## Window boundary and allowlist attacks that fail closed (identical output)
closure_lastuse, defer_lastuse, container_store, goto_label (function contains goto), labelled_continue, ifelse_lastuse (the last-use is in a window statement), strings.Map (rejected: parameter can carry code), bytes.Buffer.ReadFrom(io.Reader) (rejected), math/big (rejected, not allowlisted), crc32 custom table and atomic.Value func (rejected, dynamic call in the window). reenter_before_lastuse (genuine last use after the re-entry) is transformed and identical (stock also holds the buffer). The range-over-func attack was not run (go.mod is 1.22; not retried, unverified).

## Over-restriction (bench, -growth -typed -regions -trust-io-contract -trust-decoders)
reusebuf 1, typedreuse 6, appendgrow 3, compress 0, httpreq 0, bytepipeline 0 (matches expectation). compress loses its site because the last-use call is (*compress/flate.Writer).Write; httpreq because of net/http.ReadRequest; both are non-allowlisted calls in the window, so the losses are justified.

## CI and mergeability
test: pass on f7dc129. mergeable=MERGEABLE, mergeStateStatus=CLEAN. The head is behind main (e3bfaf0 is not an ancestor) but merges cleanly.

MERGE VERDICT: NOT VALID (RT-002 NOT FIXED: window exception admits unproven re-entry whenever a derived scalar/alias keeps the "last use" late; 101 MiB vs 0 at depth 100)
