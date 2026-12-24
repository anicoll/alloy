package parser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/diag"
)

func TestFormat(t *testing.T) {
	in := "package main\n\n\n\nimport (\n  \"fmt\"\n)\n// kept\ntype  P struct{\n x int   // x\n}\nfunc main( ){\n\n    a:=[]int{ 1,2 }   \n\tswitch len(a){\n\t\tcase 1 :\n\t\t// one\n\t\tfmt.Println( a [0] ,-1, a[1:])\n\t\tdefault:\n\t}\n\tif len(a)>0&&true{\n\tfmt.\n\tPrintln(`x\n  y`) /* c */\n\t}else{\n\t}\n}"
	want := "package main\n\nimport (\n\t\"fmt\"\n)\n// kept\ntype P struct {\n\tx int   // x\n}\nfunc main() {\n\ta := []int{ 1, 2 }\n\tswitch len(a) {\n\tcase 1:\n\t\t// one\n\t\tfmt.Println(a [0], -1, a[1:])\n\tdefault:\n\t}\n\tif len(a) > 0 && true {\n\t\tfmt.\n\t\t\tPrintln(`x\n  y`) /* c */\n\t} else {\n\t}\n}\n"
	var d diag.List
	got, err := Format("a.alloy", []byte(in), &d)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Formatting every program here must keep its tokens (Format refuses
// otherwise) and be settled after one go.
func TestFormatCorpus(t *testing.T) {
	n := 0
	err := filepath.WalkDir("..", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".alloy") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var d diag.List
		once, err := Format(path, src, &d)
		if len(d.Diags) > 0 {
			return nil // a program that is meant not to parse
		}
		if err != nil {
			return err
		}
		twice, err := Format(path, once, &d)
		if err != nil || string(once) != string(twice) {
			t.Errorf("%s: not settled after one run: %v", path, err)
		}
		n++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 100 {
		t.Errorf("only %d files seen", n)
	}
}
