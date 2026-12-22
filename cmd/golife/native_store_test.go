package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

const storedRefGap = "reference leaves tracked variables"

// storedRefPrograms put a reference to b where the native tracker does not
// follow it, then use it after b's release.
var storedRefPrograms = map[string]string{
	"field":         "var s T\n\ts.p = b\n\tb = nil\n\tsink = s.p[0]",
	"element":       "var s [1][]byte\n\ts[0] = b\n\tb = nil\n\tsink = s[0][0]",
	"map_value":     "m := map[int][]byte{}\n\tm[0] = b\n\tb = nil\n\tsink = m[0][0]",
	"composite":     "s := T{p: b}\n\tb = nil\n\tsink = s.p[0]",
	"append_elem":   "var s [][]byte\n\ts = append(s, b)\n\tb = nil\n\tsink = s[0][0]",
	"pointer":       "p := new([]byte)\n\t*p = b\n\tb = nil\n\tsink = (*p)[0]",
	"address":       "p := &b\n\tsink = (*p)[0]",
	"global":        "global = b\n\tb = nil\n\tread()",
	"interface":     "var a any\n\ta = b\n\tb = nil\n\tsink = a.([]byte)[0]",
	"own_iface":     "sink = first(b)",
	"send":          "ch := make(chan []byte, 1)\n\tch <- b\n\tb = nil\n\tx := <-ch\n\tsink = x[0]",
	"receiver":      "w := &T{p: []byte{1}}\n\tq := w\n\tw = nil\n\tq.read()",
	"method_val":    "w := &T{p: []byte{1}}\n\tf := w.read\n\tw = nil\n\tf()",
	"return_view":   "x := view(b)\n\tsink = x[0]",
	"opaque":        "r := bytes.NewReader(b)\n\tb = nil\n\tc, _ := r.ReadByte()\n\tsink = c",
	"reslice":       "x := b[1:][1:]\n\tb = nil\n\tsink = x[0]",
	"func_value":    "f := use\n\tf(b)",
	"assigned_recv": "var s T\n\ts = T{}\n\ts.count()",
}

// plainStorePrograms copy values, never a reference.
var plainStorePrograms = map[string]string{
	"value_recv": "var s T\n\ts.count()",
	"ints":       "var s T\n\ts.n = int(b[0])\n\ts.a[0] = s.n\n\tm := map[int]int{}\n\tm[0] = s.n\n\tsink = byte(m[0])",
	"bytes":      "c := make([]byte, 8)\n\tc[0] = b[0]\n\tcopy(c, b)\n\tc = append(c, b...)\n\tc = append(c, b[0])\n\tsink = c[0]",
	"lit":        "s := T{n: len(b)}\n\tv := []byte{b[0], 1}\n\tsink = v[0] + byte(s.n)",
	"own_call":   "use(b)\n\tsink = b[0]",
	"print":      "fmt.Println(b, len(b))\n\tsink = byte(bytes.Count(b, nil))",
	"alias":      "x := b\n\ty := x[1:]\n\tvar z = &y[0]\n\tsink = *z",
	"fresh_ret":  "x := fresh()\n\tsink = x[0]",
	"self_grow":  "var s T\n\ts.p = append(s.p, b[0])\n\ts.p = s.p[1:]\n\tsink = byte(len(s.p))",
}

func storedRefModule(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	imports := ""
	for _, p := range []string{"bytes", "fmt"} {
		if strings.Contains(body, p+".") {
			imports += "import \"" + p + "\"\n"
		}
	}
	helpers := ""
	if strings.Contains(body, "view(") {
		helpers = "func view(b []byte) []byte { return b[1:] }\n"
	}
	src := "package main\n\n" + imports + `
type T struct {
	p []byte
	n int
	a [1]int
}

var sink byte
var global []byte

func (t *T) read()          { sink = t.p[0] }
func (t *T) count()         { t.n++ }
func read()                 { sink = global[0] }
func use(b []byte)          { sink = b[0] }
func first(a any) byte      { return a.([]byte)[0] }
func fresh() []byte         { out := make([]byte, 8); out = append(out, 1); return out }

` + helpers + `
func main() {
	b := make([]byte, 8)
	_ = b
	` + body + "\n}\n"
	for name, data := range map[string]string{"go.mod": "module r\n\ngo 1.25\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A clean native run must not be reported over a reference the tracker lost
// (#121).
func TestStoredReferencesAreNotClean(t *testing.T) {
	bin := buildGolife(t)
	for name, body := range storedRefPrograms {
		for _, plan := range []string{"scope", "analyser"} {
			t.Run(name+"/"+plan, func(t *testing.T) {
				t.Parallel()
				out, _ := testexec.Command(bin, "run", "-shadow=native", "-plan="+plan, "-dir", storedRefModule(t, body), ".").CombinedOutput()
				if strings.Contains(string(out), "Analysis complete") || !strings.Contains(string(out), storedRefGap) {
					t.Errorf("want a stored-reference gap:\n%s", out)
				}
			})
		}
	}
	for name, body := range plainStorePrograms {
		t.Run("plain/"+name, func(t *testing.T) {
			t.Parallel()
			out, _ := testexec.Command(bin, "run", "-shadow=native", "-plan=scope", "-dir", storedRefModule(t, body), ".").CombinedOutput()
			if strings.Contains(string(out), storedRefGap) || strings.Contains(string(out), "build failed") {
				t.Errorf("copying a value is not a gap:\n%s", out)
			}
		})
	}
	t.Run("differential", func(t *testing.T) {
		out, _ := testexec.Command(bin, "verify", "-differential", "-format=json", "-dir", storedRefModule(t, storedRefPrograms["field"]), ".").CombinedOutput()
		if !strings.Contains(string(out), storedRefGap) {
			t.Errorf("verify must report the gap too:\n%s", out)
		}
	})
}

// verify -differential must name the opaque-channel gaps that run does.
func TestDifferentialReportsOpaqueChannelGaps(t *testing.T) {
	bin := buildGolife(t)
	out, _ := testexec.Command(bin, "verify", "-differential", "-format=json", "-dir", fixtureDir("native_opaque", "a1_std_signal"), ".").CombinedOutput()
	if !strings.Contains(string(out), "uninstrumented boundary") {
		t.Errorf("verify must report the opaque boundary:\n%s", out)
	}
}
