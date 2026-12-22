package challenge172

import (
	"strconv"
	"strings"
	"testing"
)

// The mechanical fault shares storage and changes nothing else: a program that
// keeps old storage shows it, one that does not prints what it did, and one
// that hides what it kept is reported as no evidence.
func TestMechanicalReuse(t *testing.T) {
	const head = "package main\n\ntype rec struct{ n int }\n\nvar calls int\n\nfunc size() int { calls++; return calls }\n\n"
	loop := func(before, body, after string) string {
		return head + "func main() {\n" + before + "\tfor i := range 3 {\n\t\t" + body + "\n\t}\n" + after + "}\n"
	}
	const bytes = "\tvar kept [][]byte\n"
	const show = "\tfor _, b := range kept {\n\t\tprintln(len(b), cap(b) >= len(b), b[0])\n\t}\n"
	for _, tc := range []struct {
		name, strategy, src string
		site                string // the text that begins the allocation
		status              string
	}{
		{"make", "bytes", loop(bytes, "b := make([]byte, 2)\n\t\tb[0] = byte(i)\n\t\tkept = append(kept, b)", show), "make([]byte, 2)", Violation},
		{"make with a capacity", "bytes", loop(bytes, "b := make([]byte, 2, 4)\n\t\tb[0] = byte(i)\n\t\tkept = append(kept, b)", show), "make([]byte, 2, 4)", Violation},
		{"make under a label", "bytes", strings.Replace(loop(bytes, "b := make([]byte, 2)\n\t\tb[0] = byte(i)\n\t\tkept = append(kept, b)\n\t\tcontinue next", show), "\tfor i :=", "next:\n\tfor i :=", 1), "make([]byte, 2)", Violation},
		{"new", "typed", loop("\tvar kept []*rec\n", "r := new(rec)\n\t\tr.n = i\n\t\tkept = append(kept, r)", "\tprintln(kept[0].n)\n"), "new(rec)", Violation},
		{"literal", "typed", loop("\tvar kept []*rec\n", "r := &rec{n: i}\n\t\tkept = append(kept, r)", "\tprintln(kept[0].n)\n"), "&rec{n: i}", Violation},
		{"variable", "typed", loop("\tvar kept []*rec\n", "var r rec\n\t\tr.n = i\n\t\tkept = append(kept, &r)", "\tprintln(kept[0].n)\n"), "r rec\n\t\tr.n", Violation},
		{"growth", "growth", loop(bytes, "var b []byte\n\t\tb = append(b, byte(i), 1)\n\t\tkept = append(kept, b)", show), "b []byte\n\t\tb =", Violation},
		{"slot", "slots", head + "var slots [2][]byte\n\nfunc put(v string) {\n\td := make([]byte, len(v))\n\tcopy(d, v)\n\tslots[1] = d\n}\n\nfunc main() {\n\tput(\"one\")\n\told := slots[1]\n\tput(\"two\")\n\tprintln(string(old))\n}\n", "make([]byte, len(v))", Violation},
		{"without a loop", "bytes", head + "var kept [][]byte\n\nfunc keep(v byte) {\n\tb := make([]byte, 1)\n\tb[0] = v\n\tkept = append(kept, b)\n}\n\nfunc main() {\n\tkeep(1)\n\tkeep(2)\n\tprintln(kept[0][0])\n}\n", "make([]byte, 1)", Violation},

		{"nothing kept", "bytes", loop("\tn := 0\n", "b := make([]byte, 4-i, 9)\n\t\tn += int(b[0]) + cap(b)\n\t\tb[0] = 9", "\tprintln(n)\n"), "make([]byte, 4-i, 9)", Transformed},
		{"the length is evaluated once", "bytes", loop("", "b := make([]byte, size())\n\t\t_, _ = b, i", "\tprintln(calls)\n"), "make([]byte, size())", Transformed},
		{"empty is not nil", "bytes", loop("", "b := make([]byte, 0)\n\t\tprintln(b == nil, i)", ""), "make([]byte, 0)", Transformed},
		{"kept and not shown", "bytes", loop(bytes, "b := make([]byte, 2)\n\t\tb[0] = byte(i)\n\t\tkept = append(kept, b)", "\tprintln(len(kept))\n"), "make([]byte, 2)", Transformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, _, ok := strings.Cut(tc.src, tc.site)
			if !ok {
				t.Fatalf("no %q", tc.site)
			}
			line := strings.Count(before, "\n") + 1
			column := len(before) - strings.LastIndex(before, "\n")
			c := Case{ID: "m_retain", Family: "f", Strategy: tc.strategy, Patterns: []string{"./m_retain"}, Semantic: "must_retain", Acceptable: []string{Declined}}
			c.Site = "m_retain/main.go:" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
			r := tempCorpus(t, map[string]string{"go.mod": goMod, "m_retain/main.go": tc.src}, c)
			// These programs print to stderr, whose first line is their record.
			want, err := r.observe(r.stockDir+"/m_retain", "")
			if err != nil {
				t.Fatal(err)
			}
			want.Stderr = ""
			r.Exp.Cases[0].Expected = want
			f, err := r.Mechanical(r.Exp.Cases[0])
			if err != nil {
				t.Fatal(err)
			}
			rec := r.Inject(&Faults{Faults: []Fault{f}})[0]
			if rec.ExecutionStatus != tc.status {
				t.Errorf("want %s, got %s\n%s", tc.status, rec, f.source)
			}
			if problem := faultProblem(rec); (problem == "") != (tc.status == Violation) {
				t.Errorf("a must_retain program: %q", problem)
			}
			rec.Mode = mechanicalControl
			if problem := faultProblem(rec); (problem == "") != (tc.status == Transformed) {
				t.Errorf("a may_reuse program: %q", problem)
			}
		})
	}
}
