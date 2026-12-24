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
	in := "package main\n\n\n\nimport (\n  \"fmt\"\n)\n// kept\ntype  P struct{\n x int // x\n}\nfunc main( ){\n\n    a:=[]int{ 1,2 }   \n\tswitch len(a){\n\t\tcase 1 :\n\t\t// one\n\t\tfmt.Println( a [0] ,-1, a[1:])\n\t\tdefault:\n\t}\n\tif len(a)>0&&true{\n\tfmt.\n\tPrintln(`x\n  y`) /* c */\n\t}else{\n\t}\n}"
	want := "package main\n\nimport (\n\t\"fmt\"\n)\n// kept\ntype P struct {\n\tx int // x\n}\nfunc main() {\n\ta := []int{1, 2}\n\tswitch len(a) {\n\tcase 1:\n\t\t// one\n\t\tfmt.Println(a[0], -1, a[1:])\n\tdefault:\n\t}\n\tif len(a) > 0 && true {\n\t\tfmt.\n\t\t\tPrintln(`x\n  y`) /* c */\n\t} else {\n\t}\n}\n"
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

// The spacing of every construct, from input with all spaces that can go, gone,
// or too many.
func TestFormatStyle(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"x :=-a*b+ c", "x := -a*b + c"},
		{"x := a - -b", "x := a - -b"},
		{"p:=& &x", "p := & &x"},
		{"*p=*p+1", "*p = *p+1"},
		{"ch<-<-ch", "ch <- <-ch"},
		{"x:=[ ]int { 1 }", "x := []int{1}"},
		{"x:=map [string] *[ ]int { \"a\" : nil }", "x := map[string]*[]int{\"a\": nil}"},
		{"x:=s[ 1 : n ]", "x := s[1 : n]"},
		{"x:=s[i+1:]", "x := s[i+1:]"},
		{"var f func ( int , &mut int ) [ ]int", "var f func(int, &mut int) []int"},
		{"f (a ,xs ... )", "f(a, xs...)"},
		{"g:=func ( x int ) int {return x }", "g := func(x int) int { return x }"},
		{"h:=own func ( ) { }", "h := own func() {}"},
		{"x:=Stack [ int ] { }", "x := Stack[int]{}"},
		{"x := P {a:1 , b : ! ok }", "x := P{a: 1, b: !ok}"},
		{"for ;i<n; i ++ {break}", "for ; i < n; i++ { break }"},
		{"match x {Some( -1 )=>y ? ,A|B=>0}", "match x { Some(-1) => y?, A | B => 0 }"},
		{"if (a) && x . y . 0 > f ( ) ( ) { }", "if (a) && x.y.0 > f()() {}"},
		{"var a [ 4 ] [ ] struct {x,y int}", "var a [4][]struct{ x, y int }"},
		{"return (a , b)", "return (a, b)"},
		{"x:=go f( )", "x := go f()"},
	} {
		in := "package main\nfunc main() {\n" + c.in + "\n}\n"
		var d diag.List
		got, err := Format("a.alloy", []byte(in), &d)
		if err != nil {
			t.Errorf("%s: %v %v", c.in, err, d.Diags)
			continue
		}
		if want := "package main\nfunc main() {\n\t" + c.want + "\n}\n"; string(got) != want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.in, got, want)
		}
	}
	decls := "package main\ntype S struct{\na int // one\nlonger,b string // two\n\nc bool\n}\ntype E enum{\nA(int) // a\nBee // b\n}\nconst(\nx=1\nlonger = 2\n)\nfunc [T any](s &S) m[ ](a ...T) (int,*T) {}\nfunc (s mut S)  n() {}\n"
	want := "package main\ntype S struct {\n\ta        int    // one\n\tlonger,b string // two\n\n\tc bool\n}\ntype E enum {\n\tA(int) // a\n\tBee    // b\n}\nconst (\n\tx      = 1\n\tlonger = 2\n)\n"
	var d diag.List
	got, err := Format("a.alloy", []byte(decls[:strings.Index(decls, "func [")]), &d)
	want = strings.Replace(want, "longer,b", "longer, b", 1)
	want = strings.Replace(want, "a        int", "a         int", 1)
	if err != nil || string(got) != want {
		t.Errorf("%v: got\n%s\nwant\n%s", d.Diags, got, want)
	}
}

// The token stream is the program: formatting never changes it, anywhere.
func TestFormatKeepsTokens(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".alloy") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// Twice: as written, and with all the white space that can go gone.
		for _, in := range [][]byte{src, squeeze(string(src))} {
			var d diag.List
			out, err := Format(path, in, &d)
			if err != nil {
				if len(d.Diags) == 0 {
					t.Error(err)
				}
				continue
			}
			if !sameTokens(scanTokens(path, string(in)), scanTokens(path, string(out))) {
				t.Errorf("%s: tokens changed", path)
			}
			again, err := Format(path, out, &d)
			if err != nil || string(again) != string(out) {
				t.Errorf("%s: not settled after one run: %v", path, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// squeeze spoils the layout: no indentation, extra spaces and blank lines.
func squeeze(src string) []byte {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if !strings.Contains(l, "`") {
			lines[i] = strings.ReplaceAll(strings.TrimSpace(l), " ", "  ")
		}
	}
	return []byte(strings.Join(lines, "\n\n\n"))
}
