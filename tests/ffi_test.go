package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const callsC = `package dep

import "ffi"

type Buf ffi.Ptr

extern func strlen(s ffi.Ptr) uint
extern func strdup(s ffi.Ptr) Buf
extern func free(b Buf)

func Twice(s string) Result[string] {
	c := ffi.NewCString(s)?
	b := strdup(c.Ptr())
	t := ffi.Text(ffi.Ptr(b)) + string(ffi.Bytes(c.Ptr(), int(strlen(c.Ptr()))))
	free(b)
	return Ok(t)
}
`

// TestAllowC: calling C needs a line of its own, which nothing else implies.
func TestAllowC(t *testing.T) {
	a := newAllowing(t)
	const main = "package main\n\nimport (\n\t\"fmt\"\n\t\"example.com/bob/dep\"\n)\n\nfunc main() {\n\tfmt.Println(dep.Twice(\"héy\"))\n\tfmt.Println(dep.Twice(\"a\\x00b\"))\n}\n"
	const line = "allow-c example.com/bob/dep"
	refused := []string{"the module example.com/bob/dep calls C, which alloy.mod doesn't allow it", "C can do anything: no other permission holds for it", "corrupt the memory of the whole program", "add to alloy.mod:  " + line, "C functions: free, strdup, strlen", "imports ffi"}
	a.try(callsC, main, "", refused...)
	a.try(callsC, main, "files net exec env clock random stdio process", refused...)
	// with runs alloyc with a line added to alloy.mod.
	with := func(dep, main, line, cmd string, status int, want ...string) {
		t.Helper()
		writeTree(t, a.app, map[string]string{"main.alloy": main, "alloy.mod": "module example.com/ann/app\n\nrequire example.com/bob/dep v1.0.0\nreplace example.com/bob/dep => ../dep\n" + line + "\n"})
		writeTree(t, a.dep, map[string]string{"dep.alloy": dep})
		a.run(a.app, status, args(cmd), want...)
	}
	with(callsC, main, line, "run .", 0, "Ok(héyhéy)\n", "Err(ffi: a zero byte in a text for C)")

	// It implies nothing either.
	with(strings.Replace(callsC, "import \"ffi\"", "import (\n\t\"ffi\"\n\t\"os\"\n)\n\nfunc G() { _ = os.Remove(\"x\") }", 1), main, line, "check .", 1, "example.com/bob/dep uses files, which alloy.mod doesn't allow")

	// Each of these alone is calling C: a declaration, ffi, and a library.
	for _, dep := range []string{"import \"ffi\"\n\nfunc F() { _ = ffi.Text(1) }", "extern func getpid() int32\n\nfunc F() {}"} {
		a.try("package dep\n\n"+dep+"\n", callsF, "", refused[0])
	}
	const plain = "package dep\n\nfunc F() {}\n"
	writeTree(t, a.dep, map[string]string{"alloy.mod": "module example.com/bob/dep\n\nlink m\n"})
	a.try(plain, callsF, "", refused[0], "C libraries: m")
	with(plain, callsF, line, "run .", 0)

	// A dependency's own line counts for nothing.
	writeTree(t, a.dep, map[string]string{"alloy.mod": "module example.com/bob/dep\n\nallow-c example.com/bob/dep\n"})
	a.try(callsC, main, "", refused[0])

	// Two modules that don't agree about a function.
	with("package dep\n\nextern func labs(x int32) int32\n\nfunc F() { _ = labs(1) }\n", "package main\n\nimport \"example.com/bob/dep\"\n\nextern func labs(x int) int\n\nfunc main() {\n\t_ = labs(1)\n\tdep.F()\n}\n", line, "check .", 1, "extern func labs is declared elsewhere with another signature", "this has to be as in the main module, at ")

	// Both lines are asked for at once.
	a.try(strings.Replace(callsC, "import \"ffi\"", "import (\n\t\"ffi\"\n\t\"os\"\n)\n\nfunc G() { _ = os.Remove(\"x\") }", 1), main, "", refused[0], "add to alloy.mod:  allow example.com/bob/dep files")

	// Exporting a C function would let others call C without a line.
	for _, use := range []string{"f := dep.SDL_Init\n\t_ = f(1)", "_ = dep.SDL_Init(1)", "defer dep.SDL_Init(1)", "(dep.SDL_Init)(1)", "f := func() { _ = dep.SDL_Init(1) }\n\tf()", "_ = dep.SDL_Init(\"x\")"} {
		with("package dep\n\nextern func SDL_Init(x int32) int32\n\nfunc F() {}\n", "package main\n\nimport \"example.com/bob/dep\"\n\nfunc main() {\n\t"+use+"\n}\n", line, "check .", 1,
			"dep.SDL_Init is a C function, which only its own module can use")
	}

	// Mistakes in the file.
	for text, want := range map[string]string{
		"allow example.com/bob/dep c":  "calling C has a line of its own, allow-c",
		line + "\n" + line:             "has two allow-c lines",
		"link -Wl,--dynamic-linker=/x": "is not the name of a library",
		"link :x.so":                   "is not the name of a library",
		"link ../x":                    "is not the name of a library",
		"link m m":                     "expected",
		"link m\nlink m":               "m is linked twice",
		"link @x":                      "is not the name of a library",
	} {
		with(plain, callsF, text, "check .", 1, want)
	}
	with(plain, callsF, "link no_such_library_here", "build -o x .", 1, "the C library no_such_library_here, which a link line of alloy.mod names, was not found")

	// What isn't in the build has no line.
	writeTree(t, a.app, map[string]string{"alloy.mod": "module example.com/ann/app\n" + line + "\n", "main.alloy": "package main\n\nfunc main() {}\n"})
	a.run(a.app, 0, args("mod tidy"), "dropped the allow-c line of example.com/bob/dep")
}

// TestAllowCGet: alloyc get says that a module calls C, or one that comes with it.
func TestAllowCGet(t *testing.T) {
	f, r := newForge(t), newRunner(t)
	moduleCache(t)
	f.commit("example.com/bob/dep", map[string]string{"alloy.mod": "module example.com/bob/dep\n\nlink m\n", "dep.alloy": callsC}, "v1.0.0")
	f.commit("example.com/eve/top", map[string]string{"alloy.mod": "module example.com/eve/top\n\nrequire example.com/bob/dep v1.0.0\nallow-c example.com/bob/dep\n",
		"top.alloy": "package top\n\nimport \"example.com/bob/dep\"\n\nfunc F() { _ = dep.Twice(\"x\") }\n"}, "v1.0.0")
	app := t.TempDir()
	r.run(app, 0, args("mod init example.com/ann/app"))
	r.run(app, 0, args("get example.com/eve/top"), "example.com/bob/dep calls C. C can do anything", "C functions: free, strdup, strlen", "C libraries: m", "\tallow-c example.com/bob/dep\n")
	writeTree(t, app, map[string]string{"main.alloy": "package main\n\nimport \"example.com/eve/top\"\n\nfunc main() { top.F() }\n"})
	r.run(app, 1, args("check ."), "the module example.com/bob/dep calls C")
	text, err := os.ReadFile(filepath.Join(app, "alloy.mod"))
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, app, map[string]string{"alloy.mod": string(text) + "allow-c example.com/bob/dep\n"})
	r.run(app, 0, args("run ."))
	if out := r.run(app, 0, args("get example.com/eve/top")); strings.Contains(out, "calls C") {
		t.Errorf("allowed already:\n%s", out)
	}
}

const sqlite = `package sqlite

import (
	"errors"
	"ffi"
)

type db ffi.Ptr
type stmt ffi.Ptr

extern func sqlite3_open(name ffi.Ptr, d mut db) int32
extern func sqlite3_prepare_v2(d db, sql string, s mut stmt, tail int) int32
extern func sqlite3_bind_int64(s stmt, i int32, v int) int32
extern func sqlite3_step(s stmt) int32
extern func sqlite3_column_text(s stmt, i int32) ffi.Ptr
extern func sqlite3_column_bytes(s stmt, i int32) int32
extern func sqlite3_finalize(s stmt) int32
extern func sqlite3_close(d db) int32
extern func sqlite3_errmsg(d db) ffi.Ptr

type DB struct {
	d db
}

func (b mut DB) drop() { _ = sqlite3_close(b.d) }

func Open(name string) Result[DB] {
	c := ffi.NewCString(name)?
	d := db(0)
	if sqlite3_open(c.Ptr(), d) != 0 {
		return Err(errors.New("cannot open " + name))
	}
	return Ok(DB{d: d})
}

// Column runs a query with one parameter and returns the first column.
func (b DB) Column(sql string, param int) Result[[]string] {
	s := stmt(0)
	if sqlite3_prepare_v2(b.d, sql, s, 0) != 0 {
		return Err(errors.New(ffi.Text(sqlite3_errmsg(b.d))))
	}
	_ = sqlite3_bind_int64(s, 1, param)
	out := []string{}
	for sqlite3_step(s) == 100 {
		p := sqlite3_column_text(s, 0)
		out = append(out, string(ffi.Bytes(p, int(sqlite3_column_bytes(s, 0)))))
	}
	_ = sqlite3_finalize(s)
	return Ok(out)
}
`

// TestSQLite wraps a real library in a dependency, and calls it from a task,
// whose stack is small, and with the address sanitizer.
func TestSQLite(t *testing.T) {
	r := newRunner(t)
	probe := exec.Command("clang", "-x", "c", "-", "-lsqlite3", "-o", os.DevNull)
	probe.Stdin = strings.NewReader("int main(void) { return 0; }\n")
	if out, err := probe.CombinedOutput(); err != nil {
		t.Skipf("SQLite's development files are not installed: %s", out)
	}
	moduleCache(t)
	app, dep := filepath.Join(t.TempDir(), "app"), t.TempDir()
	writeTree(t, dep, map[string]string{"alloy.mod": "module example.com/bob/sqlite\n\nlink sqlite3\n", "sqlite.alloy": sqlite})
	writeTree(t, app, map[string]string{
		"alloy.mod": "module example.com/ann/app\n\nrequire example.com/bob/sqlite v1.0.0\nreplace example.com/bob/sqlite => " + dep + "\nallow-c example.com/bob/sqlite\n",
		"main.alloy": `package main

import (
	"fmt"
	"example.com/bob/sqlite"
)

func ask(name string) Result[void] {
	db := sqlite.Open(":memory:")?
	_ = db.Column("create table t (n integer, name text)", 0)?
	for i := range 100 {
		_ = db.Column("insert into t values (?1, 'row ' || ?1)", i)?
	}
	fmt.Println(name, db.Column("select name from t where n >= ? order by n desc limit 2", 90)?)
	fmt.Println(name, db.Column("with recursive c(x) as (select 1 union all select x+1 from c where x < ?) select sum(x) from c", 1000)?)
	fmt.Println(db.Column("select nothing", 0))
	return Ok()
}

func main() {
	fmt.Println(ask("main"))
	scope {
		t := go ask("task")
		fmt.Println(t.wait())
	}
}
`})
	want := []string{"main [row 99 row 98]", "main [500500]", "Err(near \"nothing\": syntax error)", "task [row 99 row 98]", "task [500500]", "\nOk\n"}
	r.run(app, 0, args("run ."), want...)
	r.run(app, 0, args("run --sanitize=address ."), want...)
}

// TestExtern: what can be passed to C is, and what can't is an error of check.
func TestExtern(t *testing.T) {
	r := newRunner(t)
	dir := t.TempDir()
	for name, want := range map[string]string{
		"f(x func(int) int)": "the parameter x can't be passed to C", "f(x own string)": "x can't be", "f(x []string)": "x can't be", "f(x mut string)": "x can't be",
		"f(x P)": "x can't be", "f(x mut Q)": "x can't be", "f(x Option[int])": "x can't be", "f(x mut Option[int])": "x can't be", "f(x chan int)": "x can't be",
		"f() string": "C can't return string", "f() P": "C can't return P", "f() Option[int]": "C can't return Option[int]",
		"f(x I)": "can't be a method or have type parameters", "f[T any](x int) T": "can't be a method or have type parameters", "(p P) f() int": "can't be a method or have type parameters",
	} {
		writeTree(t, dir, map[string]string{"x.alloy": "package main\n\ntype P struct{ a int }\n\ntype Q struct{ s string }\n\ntype I interface { Name() string }\n\nextern func " + name + "\n\nfunc main() {}\n"})
		r.run(dir, 1, args("check x.alloy"), want)
	}
	// strnlen(p, n), memset(p, n, count) and such take a pointer and a length.
	writeTree(t, dir, map[string]string{"x.alloy": `package main

import (
	"ffi"
	"fmt"
	"slices"
)

type Tm struct {
	sec, min, hour, mday, mon, year, wday, yday, isdst int32
	gmtoff                                             int
	zone                                               ffi.Ptr
}

extern func getentropy(b mut []byte) int32
extern func gmtime_r(t mut int, tm mut Tm) ffi.Ptr
extern func strnlen(s string) uint
extern func abs(x int32) int32

func main() {
	b := make([]byte, 64)
	fmt.Println(getentropy(b), slices.Max(b) > 0, len(b))
	day, tm := 86400, Tm{sec: 0, min: 0, hour: 0, mday: 0, mon: 0, year: 0, wday: 0, yday: 0, isdst: 0, gmtoff: 0, zone: 0}
	_ = gmtime_r(day, tm)
	fmt.Println(tm.year, tm.mon, tm.mday, strnlen("four"), abs(-3), ffi.Text(0) == "", len(ffi.Bytes(0, 0)))
}
`})
	for _, opt := range []string{"-O0", "-O3", "--sanitize=address"} {
		r.run(dir, 0, args("run "+opt+" x.alloy"), "0 true 64\n70 0 2 4 3 true 0\n")
	}
}
