# FM-002: legacy reuse engine misses &(buf[i]) (parenthesised element address)

Same commands as FM-001 with D=docs/audit/testdata/FM-002.
Observed: stock prints `1 2 3`; legacy-transformed prints `3 3 3`; plan engine rejects (alias_stored).
Cause: internal/reuse/reuse.go useOK IndexExpr case checks only grand.(*ast.UnaryExpr); a ParenExpr grandparent hides the `&`.
