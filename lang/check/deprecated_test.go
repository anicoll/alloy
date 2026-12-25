package check

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/parser"
)

// deprecatedText returns the warnings recorded while checking src, in the
// printed form. Errors are returned separately by checkSrc.
func deprecatedWarnings(t testing.TB, name, src string) []diag.Diag {
	in := library(t)
	var d diag.List
	in.User[""] = []*ast.File{parser.ParseFile(name, []byte(src), &d)}
	if d.HasErrors() {
		t.Fatalf("parse errors: %v", d.Diags)
	}
	if p := Check(in, &d); p == nil {
		t.Fatalf("program rejected:\n%s", text(&d))
	}
	return d.Warnings
}

func TestDeprecatedStdCallWarnsButPasses(t *testing.T) {
	w := deprecatedWarnings(t, "sha1.alloy", `package main

import (
	"crypto/sha1"
	"fmt"
)

func main() {
	fmt.Println(sha1.Sum([]byte("abc")))
}
`)
	if len(w) != 1 || !strings.Contains(w[0].Msg, "Sum is deprecated") ||
		!strings.Contains(w[0].Msg, "crypto/sha256") {
		t.Fatalf("warnings = %+v, want one Sum deprecation", w)
	}
}

func TestDeprecatedOwnPackageCallDoesNotWarn(t *testing.T) {
	w := deprecatedWarnings(t, "own.alloy", `package main

import "fmt"

// Deprecated: use newer instead.
func old() int { return 1 }

func main() {
	fmt.Println(old())
}
`)
	if len(w) != 0 {
		t.Fatalf("warnings = %+v, want none inside the declaring package", w)
	}
}

func TestNotDeprecatedCallDoesNotWarn(t *testing.T) {
	w := deprecatedWarnings(t, "sha256.alloy", `package main

import (
	"crypto/sha256"
	"fmt"
)

func main() {
	fmt.Println(sha256.Sum256([]byte("abc")))
}
`)
	if len(w) != 0 {
		t.Fatalf("warnings = %+v, want none", w)
	}
}
