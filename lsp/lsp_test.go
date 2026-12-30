package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const program = `package main

import (
	"fmt"
	"strings"
)

// Point is a place.
type Point struct {
	x, y int
	name string
}

type Shape enum {
	Circle(float64)
	Empty
}

// Norm is the taxicab length of p.
func (p Point) Norm() int {
	return p.x + p.y
}

// Greet says hello.
func Greet(name string, times int) string {
	return strings.Repeat("hi "+name, times)
}

func main() {
	héllo, pt := "wörld", Point{x: 1, y: 2, name: "a"}
	s := Shape.Circle(1.0)
	fmt.Println(Greet(héllo, 2), pt.Norm(), s)
}
`

type client struct {
	t     *testing.T
	in    *io.PipeWriter
	out   chan map[string]any
	diags map[string][]any // last published per URI
	id    int
	done  chan error
}

func start(t *testing.T) *client {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &client{t: t, in: inW, out: make(chan map[string]any, 100), diags: map[string][]any{}, done: make(chan error, 1)}
	go func() {
		c.done <- Serve(inR, outW)
		outW.Close()
	}()
	go func() {
		r := bufio.NewReader(outR)
		for {
			b, err := readFrame(r)
			if err != nil {
				close(c.out)
				return
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Errorf("server wrote bad JSON: %s", b)
				continue
			}
			c.out <- m
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return c
}

func (c *client) send(body string) {
	if _, err := fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) notify(method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	c.send(string(b))
}

func (c *client) recv() map[string]any {
	select {
	case m, ok := <-c.out:
		if !ok {
			c.t.Fatal("server stopped")
		}
		if m["method"] == "textDocument/publishDiagnostics" {
			p := m["params"].(map[string]any)
			c.diags[p["uri"].(string)] = p["diagnostics"].([]any)
		}
		return m
	case <-time.After(30 * time.Second):
		c.t.Fatal("no answer from the server")
		return nil
	}
}

// call sends a request and returns its result and error.
func (c *client) call(method string, params any) (any, map[string]any) {
	c.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	c.send(string(b))
	for {
		m := c.recv()
		if id, ok := m["id"].(float64); ok && int(id) == c.id {
			e, _ := m["error"].(map[string]any)
			return m["result"], e
		}
	}
}

func (c *client) diagnostics(uri string) string {
	delete(c.diags, uri)
	for c.diags[uri] == nil {
		c.recv()
	}
	var out []string
	for _, d := range c.diags[uri] {
		d := d.(map[string]any)
		at := d["range"].(map[string]any)["start"].(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v %v", at["line"], at["character"], d["message"]))
	}
	return strings.Join(out, "\n")
}

// where is the position of the n-th occurrence of text, plus off characters.
func where(src, text string, n, off int) map[string]any {
	at := -1
	for range n {
		at += 1 + strings.Index(src[at+1:], text)
	}
	head := src[:at]
	line := strings.Count(head, "\n")
	head = head[strings.LastIndexByte(head, '\n')+1:]
	return map[string]any{"line": line, "character": len([]rune(head)) + off}
}

func params(uri string, pos map[string]any) map[string]any {
	return map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pos}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func open(t *testing.T, c *client, name, src string) string {
	uri := uriOf(filepath.Join(t.TempDir(), name))
	c.call("initialize", map[string]any{})
	c.notify("initialized", map[string]any{})
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "text": src}})
	return uri
}

func TestSession(t *testing.T) {
	c := start(t)
	uri := open(t, c, "main.alloy", program)
	if d := c.diagnostics(uri); d != "" {
		t.Fatalf("diagnostics of a good program:\n%s", d)
	}
	expect := func(what string, got any, parts ...string) {
		t.Helper()
		s := js(got)
		for _, p := range parts {
			if !strings.Contains(s, p) {
				t.Errorf("%s: no %s in %s", what, p, s)
			}
		}
	}
	hover := func(text string, n int, parts ...string) {
		t.Helper()
		r, e := c.call("textDocument/hover", params(uri, where(program, text, n, 0)))
		if e != nil {
			t.Fatal(e)
		}
		expect("hover "+text, r, parts...)
	}
	hover("héllo, 2", 1, "héllo string", "owned")
	hover("Greet(héllo", 1, "func Greet(name string, times int) string", "Greet says hello.")
	hover("name, times)", 1, "name string", "borrowed")
	hover("Norm(), s", 1, "func (p Point) Norm() int", "taxicab")
	hover("x + p.y", 1, "x int", "field of Point")
	hover("Point{x", 1, "type Point struct", "Point is a place.")
	hover("Circle(1.0", 1, "Shape.Circle(float64)")
	hover("Repeat(", 1, "func Repeat(")

	r, _ := c.call("textDocument/definition", params(uri, where(program, "Greet(héllo", 1, 2)))
	expect("definition", r, `"character":5,"line":24`)
	r, _ = c.call("textDocument/definition", params(uri, where(program, "Repeat(", 1, 0)))
	expect("definition in std", r, "strings.alloy")

	p := params(uri, where(program, "name string", 1, 0))
	p["context"] = map[string]any{"includeDeclaration": true}
	r, _ = c.call("textDocument/references", p)
	if n := len(r.([]any)); n != 2 { // the field and the literal key
		t.Errorf("references to the field: %s", js(r))
	}

	r, _ = c.call("textDocument/documentSymbol", params(uri, nil))
	expect("symbols", r, `"Point"`, `"Circle"`, `"(Point) Norm"`, `"Greet"`, `"main"`)

	// Rename: the UTF-16 columns have to be right after "é" and "ö".
	p = params(uri, where(program, "pt :=", 1, 0))
	p = params(uri, where(program, "pt.Norm", 1, 0))
	p["newName"] = "point"
	r, e := c.call("textDocument/rename", p)
	if e != nil {
		t.Fatal(e)
	}
	if n := strings.Count(js(r), `"newText":"point"`); n != 2 {
		t.Errorf("rename: %s", js(r))
	}
	p["newName"] = "s"
	if _, e := c.call("textDocument/rename", p); e == nil || !strings.Contains(js(e), "break") {
		t.Errorf("a rename that clashes: %v", e)
	}
	p = params(uri, where(program, "Repeat(", 1, 0))
	p["newName"] = "Again"
	if _, e := c.call("textDocument/rename", p); e == nil {
		t.Error("renamed something of std")
	}

	r, _ = c.call("textDocument/signatureHelp", params(uri, where(program, "2), pt", 1, 0)))
	expect("signature", r, `"activeParameter":1`, "func Greet(name string, times int) string", `"label":"times int"`)
}

func TestCompletion(t *testing.T) {
	c := start(t)
	uri := open(t, c, "main.alloy", program)
	complete := func(line string, parts []string, not ...string) {
		t.Helper()
		src := strings.Replace(program, "\tfmt.Println(Greet", line+"\n\tfmt.Println(Greet", 1)
		c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri},
			"contentChanges": []any{map[string]any{"text": src}}})
		last := line[strings.LastIndexByte(line, '\n')+1:]
		pos := where(src, last+"\n", 1, len([]rune(last)))
		r, e := c.call("textDocument/completion", params(uri, pos))
		if e != nil {
			t.Fatal(e)
		}
		s := js(r)
		for _, p := range parts {
			if !strings.Contains(s, `"label":"`+p+`"`) {
				t.Errorf("%q: no %s in %.600s", line, p, s)
			}
		}
		for _, p := range not {
			if strings.Contains(s, `"label":"`+p+`"`) {
				t.Errorf("%q: %s shouldn't be offered", line, p)
			}
		}
	}
	complete("\tpt.", []string{"x", "y", "name", "Norm"}, "Greet")
	complete("\tpt.na", []string{"name"})
	complete("\tstrings.", []string{"Repeat", "Split"}, "Greet")
	complete("\tfmt.Pri", []string{"Println"})
	complete("\tShape.", []string{"Circle", "Empty"})
	complete("\thé", []string{"héllo", "pt", "s", "Greet", "Point", "strings", "len", "for", "Some"}, "p", "times", "__Fmt")
	complete("\txs := []int{1}\n\txs.", []string{"append", "pop", "map"}, "__grow")
}

func TestBrokenProgram(t *testing.T) {
	c := start(t)
	src := `package main

func good(a int) int {
	return a
}

func broken() {
	x := (1 +
}

func main() {
	good("no")
}
`
	uri := open(t, c, "main.alloy", src)
	d := c.diagnostics(uri)
	if !strings.Contains(d, "expected") {
		t.Errorf("no syntax error:\n%s", d)
	}
	if !strings.Contains(d, "11:6 ") {
		t.Errorf("the type error of another function is missing:\n%s", d)
	}
	r, _ := c.call("textDocument/hover", params(uri, where(src, "a\n}", 1, 0)))
	if !strings.Contains(js(r), "a int") {
		t.Errorf("hover beside a syntax error: %s", js(r))
	}
	// Ownership errors come once the types are right.
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri}, "contentChanges": []any{map[string]any{"text": `package main

func take(s own string) {}

func main() {
	a := "x" + "y"
	take(a)
	take(a)
}
`}}})
	if d := c.diagnostics(uri); !strings.Contains(d, "7:") {
		t.Errorf("no ownership error:\n%s", d)
	}
}

// Half-written code that the checker once panicked on gets its own errors.
func TestHalfWritten(t *testing.T) {
	c := start(t)
	for _, h := range []struct{ name, src, want, not string }{
		{"variant.alloy", "type E enum { A; B(int) }\n\nfunc main() {\n\tmatch E.A {\n\t\tC(x) => {}\n\t\t_ => {}\n\t}\n}\n", "E has no variant C", "crashed"},
		{"if.alloy", "func main() {\n\tif { }\n}\n", "expected condition", "crashed"},
		{"elseif.alloy", "func main() {\n\tif true { } else if x := 1; { }\n}\n", "expected expression", "crashed"},
	} {
		d := c.diagnostics(open(t, c, h.name, "package main\n\n"+h.src))
		if !strings.Contains(d, h.want) || strings.Contains(d, h.not) {
			t.Errorf("%s:\n%s", h.name, d)
		}
	}
}

func TestFormattingRequest(t *testing.T) {
	c := start(t)
	uri := open(t, c, "main.alloy", "package main\nfunc main( ) {\n      x:=1\n  _=x\n}\n")
	r, _ := c.call("textDocument/formatting", params(uri, nil))
	if !strings.Contains(js(r), `func main() {\n\tx := 1\n\t_ = x\n}`) {
		t.Errorf("formatting: %s", js(r))
	}
}

func TestMalformedInput(t *testing.T) {
	c := start(t)
	code := func(m map[string]any) float64 {
		e, _ := m["error"].(map[string]any)
		n, _ := e["code"].(float64)
		return n
	}
	c.send("{not json")
	if m := c.recv(); code(m) != codeParse {
		t.Error(m)
	}
	io.WriteString(c.in, "Content-Length: nonsense\r\n\r\n")
	if m := c.recv(); code(m) != codeParse {
		t.Error(m)
	}
	c.send(`[1,2]`)
	if m := c.recv(); code(m) != codeParse {
		t.Error(m)
	}
	for _, req := range []struct {
		method string
		params any
		want   float64
	}{
		{"nothing/at/all", map[string]any{}, codeNoMethod},
		{"textDocument/hover", nil, codeBadParams},
		{"textDocument/hover", "text", codeBadParams},
		{"textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": "http://x"}}, codeBadParams},
		{"textDocument/nothing", map[string]any{"textDocument": map[string]any{"uri": "file:///x.alloy"}}, codeNoMethod},
	} {
		_, e := c.call(req.method, req.params)
		if n, _ := e["code"].(float64); n != req.want {
			t.Errorf("%s: %v", req.method, e)
		}
	}
	// Files that aren't there, positions far outside, and text that is noise.
	gone := "file:///no/such/dir/a.alloy"
	for _, m := range []string{"hover", "definition", "references", "completion", "signatureHelp", "documentSymbol", "formatting", "prepareRename"} {
		c.call("textDocument/"+m, params(gone, map[string]any{"line": 1000000, "character": -5}))
	}
	noise := []string{"", "}}}}((((", "package", "package main\nfunc (", "package main\nfunc main() { x := []int{ \"", "\x00\xff\xfe",
		"package main\ntype T struct { t T }\nfunc main() { var t T\n t.t.t. }", strings.Repeat("(", 100000),
		"package main\nfunc f[T any](x T) { x.\n}\nfunc main() { f(1)\n match 1 { "}
	dir := t.TempDir()
	for i, src := range noise {
		uri := uriOf(filepath.Join(dir, fmt.Sprintf("n%d", i), "a.alloy"))
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "text": src}})
		for _, m := range []string{"hover", "completion", "signatureHelp", "documentSymbol", "formatting", "definition"} {
			p := params(uri, map[string]any{"line": strings.Count(src, "\n"), "character": 1000})
			if _, e := c.call("textDocument/"+m, p); e != nil && e["code"].(float64) == codeInternal {
				t.Errorf("noise %d, %s: %v", i, m, e)
			}
		}
		for _, d := range c.diags[uri] {
			if strings.Contains(js(d), "compiler crashed") {
				t.Errorf("noise %d: %s", i, js(d))
			}
		}
	}
	c.call("shutdown", nil)
	c.notify("exit", nil)
	select {
	case err := <-c.done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the server didn't stop on exit")
	}
}

// Every prefix of real programs, as if being typed, must be survived.
func TestTyping(t *testing.T) {
	src, err := os.ReadFile("../examples/todo.alloy")
	if err != nil {
		t.Skip(err)
	}
	file := filepath.Join(t.TempDir(), "a.alloy")
	for n := 0; n < len(src); n += 97 {
		x := newIndex(file, map[string][]byte{file: src[:n]})
		for _, d := range x.a.Diags {
			if strings.Contains(d.Msg, "compiler crashed") {
				t.Fatalf("after %d bytes: %s", n, d.Msg)
			}
		}
	}
}

// Nothing in a shape pattern's arm that no type takes is looked at, so a rename
// of a name written there is refused rather than leave it behind.
func TestRenameSkippedArm(t *testing.T) {
	const src = `package main

import "fmt"

const extra = 1
const limit = 2
const other = 3
const taken = 4
const free = 5
const a1 = 6
const a2 = 7
const a3 = 8
const after = 9

type U struct{ A int }

func f[T any](v T) {
	match v {
		s struct => { fmt.Println(extra, s) },
		m map[_]_ => fmt.Println(limit, m),
		n int => { fmt.Println(taken, n) },
		_ => {}
	}
	match v {
		_ struct => U{1}.A + a1 + len([]int{a3}),
		xs []_ => (1) + a2
		n int => { fmt.Println(after, n) }
		_ => {}
	}
	if xs []_ := v {
		fmt.Println(other, xs)
	}
	fmt.Println(free)
}

func main() {
	f(1)
	fmt.Println(extra, limit, other, taken)
}
`
	c := start(t)
	uri := open(t, c, "main.alloy", src)
	rename := func(name string) map[string]any {
		t.Helper()
		p := params(uri, where(src, name+" = ", 1, 0))
		p["newName"] = name + "2"
		_, e := c.call("textDocument/rename", p)
		return e
	}
	for _, name := range []string{"extra", "limit", "other", "a1", "a2", "a3"} {
		if e := rename(name); e == nil || !strings.Contains(js(e), "no type takes the arm at main.alloy:") {
			t.Errorf("%s: %s", name, js(e))
		}
	}
	for _, name := range []string{"taken", "free", "after"} {
		if e := rename(name); e != nil {
			t.Errorf("%s: %s", name, js(e))
		}
	}
}
