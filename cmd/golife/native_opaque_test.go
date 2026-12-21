package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

// NATIVE-OPAQUE-001: a channel that crosses into code the transformer does
// not instrument must fail closed, never "complete, no violations".

type opaqueJSON struct {
	Complete   bool     `json:"complete"`
	Violations int      `json:"violations"`
	Gaps       []string `json:"gaps"`
}

func runNativeJSON(t *testing.T, bin, dir string) (opaqueJSON, string, error) {
	t.Helper()
	cmd := exec.Command(bin, "run", "-shadow=native", "-format=json", "-dir", dir, ".")
	cmd.Env = append(os.Environ(), "GOMAXPROCS=4")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var r opaqueJSON
	if stdout.Len() > 0 {
		if jerr := json.Unmarshal([]byte(stdout.String()), &r); jerr != nil {
			t.Fatalf("%s: bad json: %v\n%s", dir, jerr, stdout.String())
		}
	}
	return r, stdout.String() + stderr.String(), err
}

func lineOf(t *testing.T, dir, marker string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, marker) {
			return i + 1
		}
	}
	t.Fatalf("marker %q not in %s", marker, dir)
	return 0
}

func TestNativeOpaqueChannelBoundaryFailsClosed(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	cases := []struct{ name, marker string }{
		{"a1_std_signal", "signal.Notify(done"},
		{"a2_std_template_recv", "tmpl.Execute("},
		{"b1_pkg_send", "opq.Send(done)"},
		{"r1_pkg_recv", "opq.Recv(done)"},
		{"c1_iface", "n.Notify(done)"},
		{"d1_funcvalue", "opq.Sender(done)"},
		{"e1_struct", "opq.NewConfig(done)"},
		{"e2_chan_of_chan", "opq.Serve(reqs)"},
		{"e3_method_value", "f(done)"},
		{"e4_generic", "opq.SendG[int](done, 1)"},
		{"e5_global_registry", "opq.Register(done)"},
		// implicit conversion to an interface (verifier round 1)
		{"n2_range_into_any", "range chs"},
		{"n4_tuple_return_any", "return two(c)"},
		{"n3b_tuple_call_any", "take2(two(done))"},
		{"n1b_append_in_fn", "append(xs, c)"},
		{"n9b_linkname_reflect", `_ "unsafe"`},
		{"n9b_linkname_reflect", "//go:linkname"},
	}
	for _, c := range cases {
		t.Run(c.name+"#"+strings.NewReplacer("/", "_", " ", "_", `"`, "").Replace(c.marker), func(t *testing.T) {
			dir := fixtureDir("native_opaque", c.name)
			r, out, _ := runNativeJSON(t, bin, dir)
			want := fmt.Sprintf("channel crosses uninstrumented boundary at main.go:%d", lineOf(t, dir, c.marker))
			found := false
			for _, g := range r.Gaps {
				found = found || strings.Contains(g, want)
			}
			if r.Complete || !found {
				t.Fatalf("expected complete=false with a gap %q; complete=%v gaps=%v\n%s", want, r.Complete, r.Gaps, out)
			}
		})
	}
}

// The same program with every send instrumented: the violation is observed.
func TestNativeOpaquePositiveControlStillCatchesViolation(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r, out, err := runNativeJSON(t, bin, fixtureDir("native_opaque", "p1_own_sends_violating"))
	if r.Violations == 0 || err == nil {
		t.Fatalf("expected the violation to be observed (non-zero exit); violations=%d err=%v\n%s", r.Violations, err, out)
	}
}

// The rule is not blanket-incomplete: channels used only through this
// package's own functions and methods stay complete.
func TestNativeOpaqueIntraPackageStaysComplete(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r, out, err := runNativeJSON(t, bin, fixtureDir("native_opaque", "clean_intrapackage"))
	if !r.Complete || len(r.Gaps) != 0 || r.Violations != 0 || err != nil {
		t.Fatalf("expected complete, clean run; complete=%v gaps=%v violations=%d err=%v\n%s", r.Complete, r.Gaps, r.Violations, err, out)
	}
}

// A correct program whose ownership is ordered through an instrumented
// channel is still incomplete when another channel crosses the boundary: the
// tool cannot tell, so it must not claim completeness.
func TestNativeOpaqueCorrectProgramWithBoundaryIsIncomplete(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r, out, _ := runNativeJSON(t, bin, fixtureDir("native_opaque", "b1_pkg_send_control_fin"))
	if r.Complete || len(r.Gaps) == 0 {
		t.Fatalf("expected incomplete; complete=%v gaps=%v\n%s", r.Complete, r.Gaps, out)
	}
}

// NO-006: a sub-package of the analysed module cannot be built under native;
// that must be a hard failure, never a clean or complete claim.
func TestNativeOpaqueOtherModuleBuildFailureIsNotClean(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r, out, err := runNativeJSON(t, bin, fixtureDir("native_opaque", "b0_other_module"))
	if err == nil || r.Complete || strings.Contains(out, "Analysis complete") {
		t.Fatalf("expected a non-zero exit and no completeness claim; err=%v\n%s", err, out)
	}
}

// TestOpaqueChannelRuleTable exercises the positive rule statically: only the
// listed contexts are allowed; every other use of a channel-containing value
// is a gap.
func TestOpaqueChannelRuleTable(t *testing.T) {
	const pre = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"time\"\n)\n\nvar _, _, _ = fmt.Sprint, os.Exit, time.Now\n\nfunc own(c chan int) { c <- 1 }\n\nfunc two(c chan int) (chan int, int) { return c, 1 }\n\nfunc takeAny(a any) {}\n\nfunc take2(a any, n int) {}\n\nfunc vari(xs ...any) {}\n\ntype T struct{ c chan int }\n\nfunc (t *T) m(c chan int) { c <- 1 }\n\nvar g chan int\n\nvar ga any\n\ntype I interface{ M(chan int) }\n\nfunc main() {\n"
	cases := []struct {
		name, body string
		gap        bool
	}{
		{"own_call_recv_close", "c := make(chan int, 1)\n own(c)\n <-c\n close(c)\n for range c {}\n _ = len(c) + cap(c)\n if c != nil {}", false},
		{"own_method_and_field", "var t T\n t.c = make(chan int)\n t.m(t.c)\n u := &t\n u.m(u.c)", false},
		{"range_chan_of_local_slice", "cs := make([]chan int, 2)\n cs[0] = make(chan int)\n own(cs[0])", false},
		{"closure_literal_call", "c := make(chan int, 1)\n func(x chan int) { x <- 1 }(c)", false},
		// interface-destination variant of every whitelisted context
		{"dest_assign_any", "c := make(chan int)\n var a any\n a = c\n _ = a", true},
		{"dest_define_var_any", "c := make(chan int)\n var a any = c\n _ = a", true},
		{"dest_range_value_any", "cs := make([]chan int, 1)\n var a any\n for _, a = range cs {}\n _ = a", true},
		{"dest_range_key_any_map", "m := map[chan int]int{}\n var a any\n for a = range m {}\n _ = a", true},
		{"dest_range_chan_any", "cs := make(chan chan int)\n var a any\n for a = range cs {}\n _ = a", true},
		{"dest_arg_any", "takeAny(make(chan int))", true},
		{"dest_arg_variadic_any", "vari(make(chan int))", true},
		{"dest_tuple_arg_any", "take2(two(make(chan int)))", true},
		{"dest_return_any", "_ = func(c chan int) any { return c }", true},
		{"dest_tuple_return_any", "_ = func(c chan int) (any, int) { return two(c) }", true},
		{"dest_append_any", "var xs []any\n xs = append(xs, make(chan int))\n _ = xs", true},
		{"dest_tuple_assign_any", "var a any\n var n int\n a, n = two(make(chan int))\n _, _ = a, n", true},
		// the same flows into channel-typed destinations stay allowed
		{"dest_chan_tuple_arg_ok", "var c chan int\n c, _ = two(make(chan int))\n own(c)", false},
		{"dest_chan_append_ok", "var xs []chan int\n xs = append(xs, make(chan int))\n copy(xs, xs)", false},
		{"dest_chan_return_ok", "_ = func(c chan int) (chan int, int) { return two(c) }", false},
		{"dest_chan_range_ok", "cs := make([]chan int, 1)\n var c chan int\n for _, c = range cs {}\n own(c)", false},
		{"fmt_print", "c := make(chan int)\n fmt.Println(c)", true},
		{"any_conversion", "c := make(chan int)\n _ = any(c)\n var a any = c\n _ = a", true},
		{"store_own_global_chan_ok", "g = make(chan int)\n own(g)", false},
		{"store_own_global_any", "ga = make(chan int)", true},
		{"composite_literal", "_ = T{c: make(chan int)}", true},
		{"map_value_literal", "_ = map[string]chan int{\"a\": make(chan int)}", true},
		{"send_chan_over_chan", "c := make(chan chan int, 1)\n c <- make(chan int)", true},
		{"func_value_call", "f := own\n f(make(chan int))", true},
		{"interface_method", "var i I\n i.M(make(chan int))", true},
		{"method_value", "var t T\n f := t.m\n _ = f", true},
		{"std_result_chan", "<-time.After(time.Millisecond)", true},
		{"go_stdlib", "c := make(chan int)\n go fmt.Println(c)", true},
		{"return_as_interface", "_ = func() any { return make(chan int) }", true},
		{"compare_two_chans", "a, b := make(chan int), make(chan int)\n _ = a == b", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fx\n\ngo 1.21\n"), 0o644)
			os.WriteFile(filepath.Join(dir, "main.go"), []byte(pre+c.body+"\n}\n"), 0o644)
			prog, err := load.Load(load.Options{Patterns: []string{"."}, Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			gaps := opaqueChannelGapsOf(prog.Packages[0])
			if c.gap != (len(gaps) > 0) {
				t.Fatalf("gap=%v want %v: %v", len(gaps) > 0, c.gap, gaps)
			}
		})
	}
}

func TestOpaqueChannelNoTypeInfoIsAGap(t *testing.T) {
	if g := opaqueChannelGapsOf(nil); len(g) != 1 || !strings.Contains(g[0], "channel crosses uninstrumented boundary") {
		t.Fatalf("got %v", g)
	}
}

// A range over own channels into a channel-typed local is not an
// interface conversion and stays complete.
func TestNativeOpaqueRangeIntoChannelLocalStaysComplete(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r, out, err := runNativeJSON(t, bin, fixtureDir("native_opaque", "n13_range_local_ok"))
	for _, g := range r.Gaps {
		if strings.Contains(g, "uninstrumented boundary") {
			t.Fatalf("unexpected boundary gap: %v\n%s", g, out)
		}
	}
	_ = err
}
