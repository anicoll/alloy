package std_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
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

// std tells errors apart by type and kind, never by their text (SPEC 4.2): a
// change of wording would break that without a word. So the text of an error is
// only printed.
func TestErrorTexts(t *testing.T) {
	printed := regexp.MustCompile(`panic\(|Eprintf\(|WriteString\(|^\s*return e\.message\(\)$`)
	filepath.WalkDir(".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".alloy") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Error(err)
			return nil
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, ".message()") && !printed.MatchString(line) {
				t.Errorf("%s:%d: looks at the text of an error; ask for its type or kind:\n%s", path, i+1, line)
			}
		}
		return nil
	})
}
