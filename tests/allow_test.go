package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// allowing is a program with one dependency, example.com/bob/dep, that it can
// be tried with one package after another.
type allowing struct {
	runner
	app string
	dep string
}

func newAllowing(t *testing.T) *allowing {
	r := newRunner(t)
	moduleCache(t)
	dir := t.TempDir()
	a := &allowing{r, filepath.Join(dir, "app"), filepath.Join(dir, "dep")}
	writeTree(t, a.dep, map[string]string{"alloy.mod": "module example.com/bob/dep\n"})
	return a
}

// try checks main with the dependency's files. The allow line lists services.
func (a *allowing) try(dep, main, services string, want ...string) string {
	a.t.Helper()
	mod := "module example.com/ann/app\n\nrequire example.com/bob/dep v1.0.0\nreplace example.com/bob/dep => ../dep\n"
	if services != "" {
		mod += "allow example.com/bob/dep " + services + "\n"
	}
	writeTree(a.t, a.app, map[string]string{"alloy.mod": mod, "main.alloy": main})
	writeTree(a.t, a.dep, map[string]string{"dep.alloy": dep})
	status := 0
	if len(want) > 0 {
		status = 1
	}
	return a.run(a.app, status, args("check ."), want...)
}

const callsF = "package main\n\nimport \"example.com/bob/dep\"\n\nfunc main() { dep.F() }\n"

// TestAllow tries the ways in which code reaches the system.
func TestAllow(t *testing.T) {
	a := newAllowing(t)
	for _, c := range []struct{ name, imports, body, service, chain string }{
		{"call", `"os"`, `func F() { _ = os.ReadFile("x") }`, "files", "dep.F -> os.ReadFile"},
		{"not called", `"os"`, "func F() {}\n\nfunc g() { _ = os.Remove(\"x\") }", "files", "dep.g -> os.Remove"},
		{"through a function", `"os"`, "func F() { g() }\n\nfunc g() { _ = os.Getenv(\"x\") }", "env", "dep.g -> os.Getenv"},
		{"function value", `"os"`, "func F() {\n\tf := os.Remove\n\t_ = f(\"x\")\n}", "files", "os.Remove"},
		{"closure", `"os"`, "func F() {\n\tf := func() { os.Exit(1) }\n\tf()\n}", "process", "os.Exit"},
		{"task", `"net"`, "func F() {\n\tscope {\n\t\t_ = go net.LookupHost(\"x\")\n\t}\n}", "net", "net.LookupHost"},
		{"defer", `"os"`, "func F() { defer os.Exit(1) }", "process", "os.Exit"},
		{"method", `"os/exec"`, "func F() { _ = exec.Command(\"x\").Run() }", "exec", "exec.Cmd.Run"},
		{"method of a generic", `"os"`, "type S[T any] struct{ v T }\n\nfunc (s S[T]) M() { _ = os.Remove(\"x\") }\n\nfunc F() { S[int]{v: 1}.M() }", "files", "dep.S.M -> os.Remove"},
		{"interface", `"http"`, "type getter interface { Get(url string) Result[http.Response] }\n\nfunc get(g own getter) { _ = g.Get(\"x\") }\n\nfunc F() { get(http.NewClient()) }", "net", "http.Client.Get"},
		{"method value", `"os/exec"`, "func F() {\n\tc := exec.Command(\"x\")\n\tf := func() { _ = c.Run() }\n\tf()\n}", "exec", "exec.Cmd.Run"},
		{"embedded", `"http"`, "type T struct{ http.Client }\n\nfunc F() {\n\tt := T{Client: http.NewClient()}\n\t_ = t.Get(\"x\")\n}", "net", "http.Client.Get"},
		{"String method", `"os"` + "\n\t" + `"fmt"`, "type T struct{ n int }\n\nfunc (t T) String() string { return os.Hostname().or(\"\") }\n\nfunc F() { _ = fmt.Sprint(T{n: 1}) }", "env", "dep.T.String -> os.Hostname"},
		{"generated", `"os"`, "func each() Gen[int] {\n\treturn gen(func(yield func(int) bool) { _ = yield(os.Getpid()) })\n}\n\nfunc F() {\n\tfor x := range each() {\n\t\t_ = x\n\t}\n}", "process", "os.Getpid"},
		{"interface to interface", `"os/exec"`, "type any1 interface{}\n\ntype runner interface { Run() Result[exec.Output] }\n\nfunc F() {\n\tvar x any1 = exec.Command(\"x\")\n\tmatch x {\n\t\tr runner => { _ = r.Run() }\n\t\t_ => {}\n\t}\n}", "exec", "exec.Cmd.Run"},
		{"interface converted elsewhere", `"http"`, "type any1 interface{}\n\ntype getter interface { Get(url string) Result[http.Response] }\n\nfunc g(x own any1) {\n\tif c getter := x {\n\t\t_ = c.Get(\"x\")\n\t}\n}\n\nfunc F() { g(http.NewClient()) }", "net", "dep.g -> http.Client.Get"},
		{"type argument of its own", `"http"`, "type getter interface { Get(url string) Result[http.Response] }\n\ntype S[T getter] struct{ v T }\n\nfunc (s S[T]) M() { _ = s.v.Get(\"x\") }\n\nfunc F() { S[http.Client]{v: http.NewClient()}.M() }", "net", "dep.S.M -> http.Client.Get"},
		{"drop", `"os"`, "type T struct{ n int }\n\nfunc (t mut T) drop() { _ = os.Remove(\"x\") }\n\nfunc F() {}", "files", "dep.T.drop -> os.Remove"},
		{"descriptor", `"os"`, "func F() { _ = os.NewFile(1).WriteString(\"x\") }", "files", "os.NewFile"},
		{"standard output", `"os"`, "func F() { _ = os.Stdout().WriteString(\"x\") }", "stdio", "os.Stdout"},
		{"fmt", `"fmt"`, "func F() { fmt.Println(1) }", "stdio", "dep.F -> fmt.Println"},
		{"fmt, text not known", `"fmt"`, "func f(n int) { fmt.Println(n) }\n\nfunc F() { f(1) }", "stdio", "dep.f -> fmt.Println"},
		{"fmt error", `"fmt"`, "func F() { fmt.Eprintln(1) }", "stdio", "dep.F -> fmt.Println"},
		{"log", `"log"`, "func F() { log.Print(1) }", "stdio", "dep.F -> log"},
		{"clock", `"time"`, "func F() { _ = time.Now() }", "clock", "time.Now"},
		{"timer", `"time"`, "func F() { _ = <-time.After(1) }", "clock", "dep.F -> time.After"},
		{"random", `"rand"`, "func F() { _ = rand.NewSeeded() }", "random", "rand.NewSeeded"},
		{"argument of std", `"slices"` + "\n\t" + `"os"`, "func F() { _ = slices.IndexFunc([]string{\"a\"}, func(s string) bool { return os.Exists(s) }) }", "files", "os.Exists"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a.t = t
			dep := "package dep\n\nimport (\n\t" + c.imports + "\n)\n\n" + c.body + "\n"
			line := "allow example.com/bob/dep " + c.service
			a.try(dep, callsF, "", "example.com/bob/dep uses "+c.service+", which alloy.mod doesn't allow", "add to alloy.mod:  "+line, c.service+": ", c.chain)
			a.try(dep, callsF, c.service)
		})
	}
	a.t = t

	// What needs no permission: computing, and what the program hands over.
	a.try(`package dep

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"
)

func Table(out os.File, s string) Result[int] {
	r := csv.NewReader(s)
	rows := r.ReadAll()?
	w := csv.NewWriter(out)
	w.WriteAll(rows)?
	w.Flush()?
	b := bufio.NewWriter(out)
	b.WriteString(fmt.Sprintf("%d %s\n", len(rows), strings.ToUpper("rows")))
	b.Flush()?
	return Ok(len(rows))
}

func Each(f func(string)) { f("x") }

func Send(w own io.Writer) { _ = w.Write([]byte("x")) }

type Named interface { Name() string }

func Hello(n Named) string { return "hello " + n.Name() }

func Map[T any](xs []T, f func(T) int) int {
	n := 0
	for _, x := range xs {
		n += f(x)
	}
	return n
}
`, `package main

import (
	"fmt"
	"os"
	"example.com/bob/dep"
)

type me struct{ n int }

func (m me) Name() string { return os.Getenv("USER").or("me") }

func main() {
	fmt.Println(dep.Table(os.Stdout(), "a,b\n"))
	dep.Each(func(s string) { _ = os.Remove(s) })
	dep.Send(os.Stdout())
	fmt.Println(dep.Hello(me{n: 1}))
	fmt.Println(dep.Map([]string{"a"}, func(s string) int { return len(os.ReadFile(s).or([]byte{})) }))
}
`, "")

	// An http.Client gives a package the network, also when the program hands it
	// over: which of them made the one in use can't be told.
	const fetch = "package dep\n\nimport \"http\"\n\ntype getter interface { Get(url string) Result[http.Response] }\n\nfunc Fetch(g own getter) { _ = g.Get(\"x\") }\n"
	const hands = "package main\n\nimport (\n\t\"http\"\n\t\"example.com/bob/dep\"\n)\n\nfunc main() { dep.Fetch(http.NewClient()) }\n"
	a.try(fetch, hands, "", "net: dep.Fetch -> http.Client.Get")
	a.try(fetch, hands, "net")
	const log = "package dep\n\nimport \"os/exec\"\n\ntype any1 interface{}\n\nfunc Log(v any1) { _ = exec.Command(\"x\").Run() }\n\nfunc Count[T any](xs []T) int {\n\t_ = exec.Command(\"x\").Run()\n\treturn len(xs)\n}\n"
	const cmds = "package main\n\nimport (\n\t\"os/exec\"\n\t\"example.com/bob/dep\"\n)\n\nfunc main() { "
	a.try(log, cmds+"dep.Log(exec.Command(\"x\")) }\n", "", "exec: dep.Log -> exec.Cmd.Run")
	a.try(log, cmds+"_ = dep.Count([]exec.Cmd{}) }\n", "", "exec.Cmd.Run")

	a.try("package dep\n\nimport \"time\"\n\nfunc F() { _ = time.WithTimeout(time.Second, func() int { return 1 }) }\n", callsF, "")

	// An empty os.File would be standard input.
	a.try("package dep\n\nimport \"os\"\n\nfunc F() { _ = os.File{} }\n", callsF, "", "os.File can only be made by the functions of its package")

	// More than one, some of it allowed; and what isn't used does no harm.
	const two = "package dep\n\nimport (\n\t\"net\"\n\t\"os\"\n)\n\nfunc F() {\n\t_ = os.Remove(\"x\")\n\t_ = net.Dial(\"tcp\", \"x:1\")\n}\n"
	a.try(two, callsF, "", "uses files and net,", "add to alloy.mod:  allow example.com/bob/dep files net")
	a.try(two, callsF, "stdio net", "uses files, which", "change its line in alloy.mod to:  allow example.com/bob/dep files net stdio")
	a.try(two, callsF, "stdio net files")

	// A generic function is looked at once something uses it.
	const generic = "package dep\n\nimport \"os\"\n\nfunc G[T any](v T) { _ = os.Remove(\"x\") }\n\nfunc F() {}\n\nfunc H(f os.File) int { return f.Fd() }\n"
	a.try(generic, callsF, "")
	a.try(generic, strings.Replace(callsF, "dep.F()", "dep.G(1)", 1), "", "dep.G -> os.Remove")

	// Mistakes in the file.
	a.try(two, callsF, "file", `"file" can't be allowed: there are files, net,`)
	a.try(two, callsF, "files net\nallow example.com/bob/dep net", "has two allow lines")

	// run, build and test refuse it too.
	a.try(two, callsF, "", "uses files and net")
	writeTree(t, a.app, map[string]string{"main_test.alloy": "package main\n\nimport \"testing\"\n\nfunc TestF(t mut testing.T) { t.Log(\"x\") }\n"})
	for _, cmd := range []string{"run .", "build .", "test ."} {
		a.run(a.app, 1, args(cmd), "uses files and net")
	}
}

// TestAllowModules has modules that need each other, from repositories.
func TestAllowModules(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	moduleCache(t)
	f.commit("example.com/x/fetch", map[string]string{"alloy.mod": "module example.com/x/fetch\n",
		"f.alloy": "package fetch\n\nimport \"http\"\n\nfunc Get(url string) bool { return http.Get(url).is_ok() }\n\nfunc Clean(s string) string { return s + \"!\" }\n"}, "v1.0.0")
	const cat = "package cat\n\nimport \"example.com/x/fetch\"\n\nfunc F() string { return fetch.Clean(\"x\") }\n"
	f.commit("example.com/x/cat", map[string]string{
		// What a dependency allows doesn't count.
		"alloy.mod": "module example.com/x/cat\n\nrequire example.com/x/fetch v1.0.0\nallow example.com/x/fetch net\n",
		"c.alloy":   cat}, "v1.0.0")
	f.commit("example.com/x/cat", map[string]string{"c.alloy": cat + "\nfunc G() bool { return fetch.Get(\"x\") }\n"}, "v1.1.0")

	app := t.TempDir()
	writeTree(t, app, map[string]string{"main.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"example.com/x/cat\"\n)\n\nfunc main() { fmt.Println(cat.F()) }\n"})
	r.run(app, 0, args("mod init example.com/ann/app"))
	out := r.run(app, 0, args("get example.com/x/cat@v1.0.0"), "example.com/x/fetch uses net: fetch.Get -> http.Get", "\tallow example.com/x/fetch net\n")
	if strings.Contains(out, "x/cat uses") {
		t.Errorf("cat only calls what uses nothing:\n%s", out)
	}
	if text, _ := os.ReadFile(filepath.Join(app, "alloy.mod")); strings.Contains(string(text), "allow") {
		t.Errorf("get wrote an allow line:\n%s", text)
	}
	r.run(app, 1, args("check ."), "the module example.com/x/fetch uses net")
	allow := func(lines string) {
		t.Helper()
		text, err := os.ReadFile(filepath.Join(app, "alloy.mod"))
		if err != nil {
			t.Fatal(err)
		}
		writeTree(t, app, map[string]string{"alloy.mod": string(text) + lines})
	}
	allow("allow example.com/x/fetch net\n")
	r.run(app, 0, args("run ."), "x!")

	// The new version goes online by way of a module that may. It answers for
	// that itself.
	r.run(app, 0, args("get example.com/x/cat"), "require example.com/x/cat v1.1.0", "example.com/x/cat uses net: cat.G -> fetch.Get -> http.Get", "\tallow example.com/x/cat net\n")
	r.run(app, 1, args("run ."), "the module example.com/x/cat uses net", "cat.G -> fetch.Get -> http.Get")
	allow("allow example.com/x/cat net // it fetches cats\nallow example.com/x/gone files\n")
	r.run(app, 0, args("run ."), "x!")

	// What doesn't parse hides nothing else.
	f.commit("example.com/x/broken", map[string]string{"alloy.mod": "module example.com/x/broken\n",
		"a.alloy": "package broken\n\nimport \"os\"\n\nfunc A() { _ = os.Remove(\"x\") }\n", "testdata/bad.alloy": "package bad\n\nfunc {{{\n", "sub/bad.alloy": "package bad\n\nfunc {{{\n"}, "v1.0.0")
	r.run(app, 0, args("get example.com/x/broken"), "broken.A -> os.Remove", "allow example.com/x/broken files", "example.com/x/broken has errors")

	r.run(app, 0, args("mod tidy"), "dropped the allow line of example.com/x/gone")
	text, _ := os.ReadFile(filepath.Join(app, "alloy.mod"))
	if s := string(text); strings.Contains(s, "gone") || !strings.Contains(s, "allow example.com/x/fetch net\nallow example.com/x/cat net // it fetches cats\n") {
		t.Errorf("after tidy:\n%s", s)
	}
}
