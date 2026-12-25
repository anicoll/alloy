package std_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/parser"
)

// Every .alloy file in std, the test corpus, the examples and the benchmarks
// must parse.
func TestParse(t *testing.T) {
	for _, root := range []string{".", "../tests", "../examples", "../bench", "../compat"} {
		filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".alloy") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Error(err)
				return nil
			}
			var d diag.List
			parser.ParseFile(path, src, &d)
			// Programs under tests/fail may be rejected by the parser.
			if strings.Contains(path, "/fail/") {
				return nil
			}
			if d.HasErrors() {
				var b strings.Builder
				d.Print(&b)
				t.Errorf("%s:\n%s", path, b.String())
			}
			return nil
		})
	}
}
