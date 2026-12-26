package tests

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"time"
)

type (
	goSt int
	goFl float64
	goBl bool
	goBy byte
	goPb byte
)

func (goSt) String() string { return "st" }
func (goFl) String() string { return "fl" }
func (goBl) String() string { return "bl" }
func (goBy) String() string { return "by" }

// Verbs, flags, widths and precisions on lists and arrays against Go's fmt.
func TestFmtListsAgainstGo(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var src, want strings.Builder
	src.WriteString("package main\n\nimport \"fmt\"\n\ntype name struct{ n int }\n\nfunc (x name) String() string {\n\treturn \"n\"\n}\n\n")
	// Named numbers and bools with a String method, and named bytes.
	for _, t := range []string{"st int", "fl float64", "bl bool", "by byte", "pb byte"} {
		kind, _, _ := strings.Cut(t, " ")
		fmt.Fprintf(&src, "type %s\n\n", t)
		if kind != "pb" {
			fmt.Fprintf(&src, "func (x %s) String() string {\n\treturn \"%s\"\n}\n\n", kind, kind)
		}
	}
	word := func() string {
		al := []string{"a", "B", " ", "\"", "\\", "é", "€", "\n", "\t", "\x00", "\xff", "0"}
		s := ""
		for range rng.Intn(5) {
			s += al[rng.Intn(len(al))]
		}
		return s
	}
	// list makes a list or array literal of one of the element types.
	list := func(kind int) (string, any, string) {
		n := rng.Intn(4)
		var lit []string
		switch kind {
		case 0:
			v := make([]string, n)
			for i := range v {
				v[i] = word()
				lit = append(lit, strconv.Quote(v[i]))
			}
			return "[]string{" + strings.Join(lit, ", ") + "}", v, "qsv"
		case 1:
			v := make([]byte, n)
			for i := range v {
				v[i] = byte(rng.Intn(256))
				lit = append(lit, strconv.Itoa(int(v[i])))
			}
			return "[]byte{" + strings.Join(lit, ", ") + "}", v, "xXqdvo"
		case 2:
			var v [3]byte
			for i := range v {
				v[i] = byte(rng.Intn(256))
				lit = append(lit, strconv.Itoa(int(v[i])))
			}
			return "[3]byte{" + strings.Join(lit, ", ") + "}", v, "xXqdv"
		case 3:
			v := make([]int, n)
			for i := range v {
				v[i] = rng.Intn(400) - 200
				lit = append(lit, strconv.Itoa(v[i]))
			}
			return "[]int{" + strings.Join(lit, ", ") + "}", v, "vdxXob"
		case 4:
			v := make([]rune, n)
			for i := range v {
				v[i] = []rune{'a', '\'', ' ', 'é', '€', '\n'}[rng.Intn(6)]
				lit = append(lit, strconv.Itoa(int(v[i])))
			}
			return "[]rune{" + strings.Join(lit, ", ") + "}", v, "qcdU"
		case 5:
			v := make([]float64, n)
			for i := range v {
				v[i] = float64(rng.Intn(100000)-50000) / 128
				lit = append(lit, strconv.FormatFloat(v[i], 'f', -1, 64))
			}
			return "[]float64{" + strings.Join(lit, ", ") + "}", v, "vfeg"
		case 6:
			v := [][]string{{word(), word()}, {}}
			return fmt.Sprintf("[][]string{[]string{%q, %q}, []string{}}", v[0][0], v[0][1]), v, "qv"
		case 7:
			v := [][]byte{[]byte(word()), []byte(word())}
			return fmt.Sprintf("[][]byte{[]byte(%q), []byte(%q)}", v[0], v[1]), v, "xXqd"
		case 8:
			v := []uint16{uint16(rng.Intn(65536)), 7}
			return fmt.Sprintf("[]uint16{%d, %d}", v[0], v[1]), v, "vdxb"
		default:
			v := []bool{true, false}
			return "[]bool{true, false}", v, "vt"
		}
	}
	for i := range 500 {
		lit, v, verbs := list(i % 10)
		verb := verbs[rng.Intn(len(verbs))]
		flags := ""
		may := "-0"
		switch {
		case verb == 'x' || verb == 'X':
			may = "-0# "
		case strings.IndexByte("dobfeg", verb) >= 0:
			may = "-0+ "
		}
		for _, c := range may {
			if rng.Intn(4) == 0 {
				flags += string(c)
			}
		}
		format := "%" + flags
		var stars []any
		switch rng.Intn(4) {
		case 0:
			format += strconv.Itoa(rng.Intn(14))
		case 1:
			format += "*"
			stars = append(stars, rng.Intn(25)-12)
		}
		// Go gives %d and %c no use for a precision that is worth copying.
		if strings.IndexByte("xXqsvfeg", verb) >= 0 {
			switch rng.Intn(5) {
			case 0:
				format += "." + strconv.Itoa(rng.Intn(4))
			case 1:
				format += ".*"
				stars = append(stars, rng.Intn(4))
			}
		}
		// Go's %v of an integer takes a precision as %d does, of a float as %g.
		format += string(verb) + "|"
		args := ""
		for _, s := range stars {
			args += fmt.Sprint(s) + ", "
		}
		fmt.Fprintf(&src, "func f%d() {\n\tfmt.Printf(%q, %s%s)\n\tfmt.Println()\n}\n\n", i, format, args, lit)
		fmt.Fprintf(&want, format, append(stars, v)...)
		want.WriteString("\n")
	}
	src.WriteString("func main() {\n")
	for i := range 500 {
		fmt.Fprintf(&src, "\tf%d()\n", i)
	}
	// Elements with a String method.
	src.WriteString("\tns := []name{name{1}, name{2}}\n\tfmt.Printf(\"%v %s %q %5s\\n\", ns, ns, ns, ns)\n")
	src.WriteString("\tfmt.Println(fmt.Sprintf(\"%q\", []error{fmt.Errorf(\"a b\")}))\n}\n")
	want.WriteString("[n n] [n n] [\"n\" \"n\"] [    n     n]\n[\"a b\"]\n")

	// The number verbs print the values, not what String makes of them.
	named := func(lit string, v any, verbs ...string) {
		for _, verb := range verbs {
			fmt.Fprintf(&src, "\tfmt.Printf(\"%%%s|\\n\", %s)\n", verb, lit)
			fmt.Fprintf(&want, "%"+verb+"|\n", v)
		}
	}
	src.WriteString("func named() {\n")
	named("[]st{st(65), st(2)}", []goSt{65, 2}, "d", "o", "b", "c", "U", "v", "s", "q", "5d", "5v")
	named("[]fl{fl(1.5)}", []goFl{1.5}, ".2f", "e", "g", "v")
	named("[]bl{bl(true)}", []goBl{true}, "t", "v")
	named("[]by{by(1), by(171)}", []goBy{1, 171}, "d", "x", "X", "q", "v", "o")
	named("[]pb{pb(1), pb(171)}", []goPb{1, 171}, "d", "x", "X", "q", "v")
	src.WriteString("}\n")

	bin := buildAlloy(t, strings.Replace(src.String(), "func main() {\n", "func main() {\n\tdefer named()\n", 1))
	out, errs, code := command(".", "", time.Minute, bin)
	if code != 0 || out != want.String() {
		got, exp := strings.Split(out, "\n"), strings.Split(want.String(), "\n")
		i := 0
		for i < len(got)-1 && got[i] == exp[i] {
			i++
		}
		t.Errorf("code %d, line %d is %q, want %q\n%s", code, i, got[i], exp[i], errs)
		if _, after, ok := strings.Cut(src.String(), fmt.Sprintf("func f%d() {", i)); ok {
			t.Log(after[:strings.Index(after, "}\n\n")])
		}
	}
}
