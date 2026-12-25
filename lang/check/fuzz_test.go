package check

import (
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/parser"
)

var lexeme = regexp.MustCompile(`"[^"\n]*"|\w+|\s+|[^\w\s]`)

// TestBroken damages good programs token by token. The checker may accept or
// reject the result, but not panic or hang. ALLOY_FUZZ=seed runs longer.
func TestBroken(t *testing.T) {
	files, _ := filepath.Glob("../tests/run/*.alloy")
	more, _ := filepath.Glob("../examples/*.alloy")
	files = append(files, more...)
	lib := library(t)
	rounds := 40
	if os.Getenv("ALLOY_FUZZ") != "" {
		rounds = 3000
	}
	if testing.Short() {
		rounds = 1
	}
	seed, _ := strconv.ParseInt(os.Getenv("ALLOY_FUZZ"), 10, 64)
	r := rand.New(rand.NewSource(seed))
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		good := lexeme.FindAllString(string(b), -1)
		for range rounds {
			toks := append([]string(nil), good...)
			for range 1 + r.Intn(3) {
				i, j := r.Intn(len(toks)), r.Intn(len(toks))
				switch r.Intn(3) {
				case 0:
					toks[i] = toks[j]
				case 1:
					toks[i] = ""
				case 2:
					toks[i], toks[j] = toks[j], toks[i]
				}
			}
			src := strings.Join(toks, "")
			var d diag.List
			f := parser.ParseFile(path, []byte(src), &d)
			if d.HasErrors() {
				continue // the driver stops here
			}
			func() {
				defer func() {
					if p := recover(); p != nil {
						os.WriteFile(filepath.Join(os.TempDir(), "broken.alloy"), []byte(src), 0o644)
						t.Errorf("%s: panic: %v", path, p)
						if os.Getenv("ALLOY_FUZZ") != "" {
							panic(p)
						}
					}
				}()
				in := *lib
				in.User = map[string][]*ast.File{"": {f}}
				Check(&in, &d)
			}()
		}
	}
}
