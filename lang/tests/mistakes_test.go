// Code of typical mistakes of Go programmers, and what alloyc says about them.
package tests

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/driver"
)

var mistakes = []struct {
	name, src, want string
	errors          int // how many, when it matters
}{
	{"nil_compare", `package main

import "fmt"

func main() {
	var x *int
	if x != nil {
	}
	fmt.Println()
}
`, "there is no nil to compare with", 0},
	{"nil_return", `package main

import "fmt"

func f() (*int, error) {
	return nil, nil
}

func main() {
	_, _ = f()
	fmt.Println()
}
`, "there is no nil", 0},
	{"multi_return_err", `package main

import "fmt"

func f() (int, error) {
	return 1, nil
}

func main() {
	v, err := f()
	if err != nil {
		fmt.Println(v)
	}
	fmt.Println()
}
`, "return a Result[T] instead of (T, error)", 0},
	{"unused_var", `package main

import "fmt"

func main() {
	x := 1
	fmt.Println()
}
`, "declared and not used: x", 0},
	{"unused_import", `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println()
}
`, "\"os\" is imported and not used", 0},
	{"missing_import", `package main

func main() {
	fmt.Println()
	strings.ToUpper("a")
}
`, "add import \"strings\"", 0},
	{"misspelled_var", `package main

import "fmt"

func main() {
	count := 1
	fmt.Println(cont)
	fmt.Println()
}
`, "did you mean count?", 1},
	{"misspelled_func", `package main

import "fmt"

func greet() {}

func main() {
	gret()
	fmt.Println()
}
`, "did you mean greet?", 0},
	{"misspelled_method", `package main

import "fmt"

func main() {
	var xs []int
	xs.apend(1)
	fmt.Println()
}
`, "did you mean append?", 0},
	{"misspelled_pkgfunc", `package main

import "fmt"

func main() {
	fmt.Printl("x")
	fmt.Println()
}
`, "did you mean fmt.Print?", 0},
	{"misspelled_field", `package main

import "fmt"

type P struct {
	name string
}

func main() {
	p := P{name: "a"}
	fmt.Println(p.nam)
	fmt.Println()
}
`, "did you mean name?", 0},
	{"misspelled_type", `package main

import "fmt"

type Point struct {
	x int
}

func main() {
	var x Pont
	_ = x
	fmt.Println()
}
`, "did you mean Point?", 0},
	{"lowercase_stdfunc", `package main

import "fmt"

func main() {
	fmt.println("x")
	fmt.Println()
}
`, "did you mean fmt.Println?", 0},
	{"int_plus_float", `package main

import "fmt"

func main() {
	a := 1
	b := 2.5
	fmt.Println(a + b)
	fmt.Println()
}
`, "int(b)", 0},
	{"int_plus_string", `package main

import "fmt"

func main() {
	a := 1
	fmt.Println("a" + a)
	fmt.Println()
}
`, "strconv.Itoa(a)", 0},
	{"int64_int", `package main

import "fmt"

func main() {
	var a int32 = 1
	var b int = a
	_ = b
	fmt.Println()
}
`, "convert it: int(a)", 0},
	{"wrong_arg_count", `package main

import "fmt"

func add(a, b int) int {
	return a + b
}

func main() {
	add(1)
	fmt.Println()
}
`, "it is declared as add(a int, b int)", 0},
	{"wrong_arg_type", `package main

import "fmt"

func add(a, b int) int {
	return a + b
}

func main() {
	add("1", 2)
	fmt.Println()
}
`, "strconv.Atoi", 0},
	{"assign_param", `package main

import "fmt"

func f(a int) {
	a = 2
}

func main() {
	f(1)
	fmt.Println()
}
`, "declare the parameter with mut", 0},
	{"modify_borrowed_list", `package main

import "fmt"

func f(a []int) {
	a.append(2)
}

func main() {
	xs := []int{1}
	f(xs)
	fmt.Println()
}
`, "declare the parameter with mut", 0},
	{"modify_borrowed_struct", `package main

import "fmt"

type P struct {
	n int
}

func f(p P) {
	p.n = 1
}

func main() {
	p := P{}
	f(p)
	fmt.Println()
}
`, "y := p", 0},
	{"use_after_move", `package main

import "fmt"

func main() {
	a := []string{"x"}
	b := a
	fmt.Println(a, b)
	fmt.Println()
}
`, "write a.clone()", 0},
	{"append_assign", `package main

import "fmt"

func main() {
	var xs []int
	xs = append(xs, 1)
	ys := append(xs, 2)
	fmt.Println(xs, ys)
	fmt.Println()
}
`, "write xs.clone()", 0},
	{"pointer_receiver", `package main

import "fmt"

type P struct {
	n int
}

func (p *P) inc() {
	p.n++
}

func main() {
	
	fmt.Println()
}
`, "declare p mut P", 0},
	{"address_of_pointer_param", `package main

import "fmt"

type P struct {
	n int
}

func inc(p *P) {
	p.n++
}

func main() {
	p := P{}
	inc(&p)
	fmt.Println()
}
`, "pass the value without &", 0},
	{"nil_map_var", `package main

import "fmt"

func main() {
	var m map[string]int = nil
	_ = m
	fmt.Println()
}
`, "there is no nil", 0},
	{"make_slice_type", `package main

import "fmt"

func main() {
	xs := make([]int)
	_ = xs
	fmt.Println()
}
`, "make([]T, 0, n)", 0},
	{"slice_of_interface", `package main

import "fmt"

func main() {
	var x interface{} = 1
	_ = x
	fmt.Println()
}
`, "[T any]", 0},
	{"type_assertion", `package main

import "fmt"

type S interface {
	a()
}

type C struct{}

func (c C) a() {}

func main() {
	var s S = C{}
	if c, ok := s.(C); ok {
		_ = c
	}
	fmt.Println()
}
`, "use match", 0},
	{"type_switch", `package main

import "fmt"

func main() {
	x := 1
	switch v := x.(type) {
	case int:
		_ = v
	}
	fmt.Println()
}
`, "type switches are not supported", 1},
	{"while", `package main

import "fmt"

func main() {
	i := 0
	while i < 3 {
		i++
	}
	fmt.Println()
}
`, "write for condition", 1},
	{"missing_brace_else", `package main

import "fmt"

func main() {
	if true {
	}
	else {
	}
	fmt.Println()
}
`, "else must be on the same line", 0},
	{"paren_if_no_brace", `package main

import "fmt"

func main() {
	if (true) fmt.Println()
	fmt.Println()
}
`, "always has braces", 0},
	{"semicolon_comma", `package main

import "fmt"

type P struct {
	n int
}

func main() {
	p := P{
		n: 1
	}
	_ = p
	fmt.Println()
}
`, "before the end of the line", 1},
	{"struct_commas", `package main

import "fmt"

type P struct {
	a int,
	b int,
}

func main() {
	
	fmt.Println()
}
`, "without commas", 0},
	{"missing_return", `package main

import "fmt"

func f(a int) int {
	if a > 0 {
		return 1
	}
}

func main() {
	_ = f(1)
	fmt.Println()
}
`, "missing return", 0},
	{"range_string_concat", `package main

import "fmt"

func main() {
	var b strings.Builder
	_ = b
	fmt.Println()
}
`, "add import \"strings\"", 0},
	{"errors_new_return", `package main

import "fmt"

func f() error {
	return "bad"
}

func main() {
	_ = f()
	fmt.Println()
}
`, "errorf(\"..\")", 0},
	{"result_unhandled", `package main

import (
	"fmt"
	"strconv"
)

func main() {
	n := strconv.Atoi("1")
	fmt.Println(n + 1)
	fmt.Println()
}
`, ".unwrap()", 0},
	{"option_unhandled", `package main

import "fmt"

func main() {
	m := map[string]int{}
	v := m.get("a")
	fmt.Println(v + 1)
	fmt.Println()
}
`, ".unwrap()", 0},
	{"map_comma_ok", `package main

import "fmt"

func main() {
	m := map[string]int{}
	v, ok := m["a"]
	fmt.Println(v, ok)
	fmt.Println()
}
`, "m.get_or(k, default)", 0},
	{"try_outside_result", `package main

import "fmt"

func f() Result[void] {
	return Ok()
}

func main() {
	f()?
	fmt.Println()
}
`, "must return Result", 0},
	{"go_closure_capture", `package main

import "fmt"

func main() {
	n := 0
	for i := range 3 {
		go func() { n += i }()
	}
	fmt.Println(n)
	fmt.Println()
}
`, "Atomic, Mutex or channel", 0},
	{"waitgroup", `package main

import (
	"fmt"
	"sync"
)

func main() {
	var wg sync.WaitGroup
	wg.Add(1)
	fmt.Println()
}
`, "there is no WaitGroup", 0},
	{"chan_of_dir", `package main

import "fmt"

func f(ch <-chan int) {}

func main() {
	
	fmt.Println()
}
`, "no direction", 0},
	{"switch_fallthrough", `package main

import "fmt"

func main() {
	switch 1 {
	case 1:
		fallthrough
	case 2:
	}
	fmt.Println()
}
`, "there is no fallthrough", 0},
	{"match_not_exhaustive", `package main

import "fmt"

type E enum {
	A
	B
}

func main() {
	var e E = E.A
	match e {
		A => fmt.Println()
	}
	fmt.Println()
}
`, "B is not handled", 0},
	{"const_assign", `package main

import "fmt"

func main() {
	const x = 1
	x = 2
	fmt.Println()
}
`, "it is a constant", 0},
	{"redeclare", `package main

import "fmt"

func main() {
	x := 1
	x := 2
	_ = x
	fmt.Println()
}
`, "use = to assign", 0},
	{"undeclared_assign", `package main

import "fmt"

func main() {
	x = 2
	fmt.Println()
}
`, "declare a variable with x :=", 0},
	{"bool_int", `package main

import "fmt"

func main() {
	x := 1
	if x {
	}
	fmt.Println()
}
`, "x != 0", 0},
	{"len_method", `package main

import "fmt"

func main() {
	xs := []int{}
	fmt.Println(xs.len(), xs.Len())
	fmt.Println()
}
`, "len(xs)", 0},
	{"string_index_cmp", `package main

import "fmt"

func main() {
	s := "abc"
	if s[0] == "a" {
	}
	fmt.Println()
}
`, "compare it with 'a'", 0},
	{"new_struct", `package main

import "fmt"

type P struct {
	n int
}

func main() {
	p := new(P)
	_ = p
	fmt.Println()
}
`, "box(v)", 0},
	{"init_func", `package main

import "fmt"

func init() {
}

var global = 1

func main() {
	
	fmt.Println()
}
`, "package variables are not allowed", 0},
	{"labeled_goto", `package main

import "fmt"

func main() {
	goto end
	end:
	fmt.Println()
}
`, "there is no goto", 0},
	{"defer_closure_recover", `package main

import "fmt"

func main() {
	defer func() {
		if r := recover(); r != nil {
		}
	}()
	fmt.Println()
}
`, "there is no recover", 0},
	{"generic_constraint", `package main

import "fmt"

func max2[T constraints.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func main() {
	_ = max2(1, 2)
	fmt.Println()
}
`, "write ordered", 0},
	{"printf_verb_args", `package main

import "fmt"

func main() {
	fmt.Printf("%d %d\n", 1)
	fmt.Println()
}
`, "2 verbs for 1 value", 0},
	{"string_int_conv", `package main

import (
	"fmt"
	"strconv"
)

func main() {
	s := "x" + string(65) + strconv.Itoa("a")
	fmt.Println()
}
`, "string(rune(n))", 0},
	{"return_count", `package main

import "fmt"

func f() int {
	return 1, 2
}

func main() {
	_ = f()
	fmt.Println()
}
`, "return has 2 values", 0},
	{"method_value", `package main

import "fmt"

type P struct {}

func (p P) inc() {}

func main() {
	p := P{}
	f := p.inc
	f()
	fmt.Println()
}
`, "for a function value", 0},
	{"embedded", `package main

import "fmt"

type A struct {}

type B struct {
	A
}

func main() {
	
	fmt.Println()
}
`, "embedded fields", 0},
	{"export_access", `package main

import (
	"fmt"
	"strings"
)

func main() {
	p := strings.Builder{}
	_ = p.buf
	fmt.Println()
}
`, "not exported", 0},
}

func TestMistakes(t *testing.T) {
	if len(mistakes) < 60 {
		t.Errorf("only %d mistakes", len(mistakes))
	}
	dir := t.TempDir()
	for _, m := range mistakes {
		file := filepath.Join(dir, m.name+".alloy")
		if err := os.WriteFile(file, []byte(m.src), 0o644); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := driver.Check(driver.Options{Input: file, Stdout: &out, Stderr: &out})
		got := out.String()
		if err == nil || !strings.Contains(got, m.want) {
			t.Errorf("%s: want %q, got %v\n%s", m.name, m.want, err, got)
		}
		if n := strings.Count(got, ": error: "); m.errors > 0 && n != m.errors {
			t.Errorf("%s: %d errors, want %d\n%s", m.name, n, m.errors, got)
		}
	}
}
