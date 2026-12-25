package codegen

import (
	"strings"
	"testing"
)

// LLVM rewrites free(realloc(p)) to free(p) for a known realloc and keeps the
// other arguments of free. rt_free takes the block's size, so it must not know.
func TestReallocIsNotAnnounced(t *testing.T) {
	if strings.Contains(rtDecls["rt_realloc"], "allockind") {
		t.Error("rt_realloc is declared with allockind: freed sizes would be wrong")
	}
}
