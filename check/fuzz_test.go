package check

import (
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
)

var lexeme = regexp.MustCompile(`"[^"\n]*"|\w+|\s+|[^\w\s]`)

// checkBroken parses and checks damaged source as the language server does:
// syntax errors don't stop it, and it records what the editor asks about.
func checkBroken(t *testing.T, lib *Input, path, src string) {
	var d diag.List
	f := parser.ParseFile(path, []byte(src), &d)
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
	in.Info = &Info{}
	Check(&in, &d)
}

// TestCut cuts, deletes, doubles and misspells at every token boundary of a
// few programs, as typing and pasting do.
func TestCut(t *testing.T) {
	lib := library(t)
	const path = "../tests/run/arm_if_value.alloy"
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b := string(file) + `
const limit = 1

func pick(ok bool) int {
	if ok {
		return limit
	} else if !ok {
		return func() int { return 2 }()
	}
	return 3
}
`
	toks := lexeme.FindAllString(b, -1)
	at := 0
	for i, tok := range toks {
		head, tail := b[:at], b[at+len(tok):]
		at += len(tok)
		if strings.TrimSpace(tok) == "" || testing.Short() && i%20 != 0 {
			continue
		}
		checkBroken(t, lib, path, head)
		checkBroken(t, lib, path, head+tail)
		checkBroken(t, lib, path, head+tok+" "+tok+tail)
		checkBroken(t, lib, path, head+"Nope"+tail)
	}
}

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
			if parser.ParseFile(path, []byte(src), &d); d.HasErrors() {
				continue // TestCut has the half-written ones
			}
			checkBroken(t, lib, path, src)
		}
	}
}
