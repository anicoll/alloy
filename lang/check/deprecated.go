package check

import (
	"strings"

	"github.com/anicoll/alloy/lang/ast"
)

// deprecatedNote returns the text after a "Deprecated:" line in a declaration's
// Doc, or "" if there is none. The marking lives in the source, beside the
// declaration it describes, as Go does; the parser attaches the comment lines
// directly above a declaration to its Doc. A deprecation is announced this
// way for at least one release before the function is removed (docs/STABILITY.md).
func deprecatedNote(doc string) string {
	for _, line := range strings.Split(doc, "\n") {
		if rest, ok := strings.CutPrefix(line, "Deprecated:"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// warnDeprecated warns at a call to a deprecated function, except when the
// call comes from the function's own package: internal uses are the package
// migrating itself, and only the public surface is being retired.
func (f *fn) warnDeprecated(fo *funcObj, pos ast.Pos) {
	if fo.pkg == f.pkg {
		return
	}
	if note := deprecatedNote(fo.d.Doc); note != "" {
		f.c.d.Warnf(pos, "%s is deprecated: %s", fo.d.Name, note)
	}
}
