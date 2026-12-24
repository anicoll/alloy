package main

import (
	"fmt"
	"strings"
)

// Tight kernels aim at bounds-check hoisting and elimination: unguarded
// accesses through matrices and struct fields, in range unless risky.

const tightShared = `
type Grid struct {
	cells []int
	w int
}
`

func (g *Gen) tight(name string, risky bool) *Node {
	r := g.r.Intn
	R, C := 1+r(5), 1+r(5)
	var b strings.Builder
	fmt.Fprintf(&b, "func %s() {\n", name)
	// Three square-able matrices, a list and a struct holding one.
	ragged := -1
	if risky && g.pct(50) {
		ragged = r(R)
	}
	for _, m := range []string{"x", "y", "z"} {
		fmt.Fprintf(&b, "%s := [][]int{}\nfor r := range %d {\nw := %d\nif r == %d {\nw--\n}\nrow := make([]int, w)\nfor c := range len(row) {\nrow[c] = r*7 + c + %d\n}\n%s = append(%s, row)\n}\n", m, R, C, ragged, r(9), m, m)
		ragged = -1
	}
	fmt.Fprintf(&b, "a := make([]int, %d)\nfor i := range len(a) {\na[i] = i + %d\n}\n", R*C, r(9))
	fmt.Fprintf(&b, "g := Grid{cells: make([]int, %d), w: %d}\nacc := %d\nrows := %d\ncols := %d\n", R*C, C, r(9), R, C)
	bound := func(name string) string {
		if risky && g.pct(6) {
			return name + "+1"
		}
		if g.pct(20) {
			return name + "-1"
		}
		return name
	}
	mat := func() string { return pick(g, []string{"x", "y", "z"}) }
	for n := 2 + r(3); n > 0; n-- {
		outer := fmt.Sprintf("for i := %d; i < %s; i++ {\n", r(2), bound("rows"))
		// inner statements use i and j; j < cols.
		var body []string
		for k := 1 + r(4); k > 0; k-- {
			m, m2 := mat(), mat()
			var st string
			switch r(12) {
			case 0:
				st = fmt.Sprintf("%s[i][j] += %s[i][j] + %d", m, m2, r(9))
			case 1:
				st = fmt.Sprintf("acc = acc*3 + %s[i][j]", m)
			case 2:
				st = "g.cells[i*g.w+j] += acc & 255"
			case 3:
				st = fmt.Sprintf("a[i*cols+j] = %s[i][j] + j", m)
			case 4:
				st = fmt.Sprintf("acc += a[i*cols+j] + g.cells[j] + %s[i][cols-1-j]", m)
			case 5:
				st = fmt.Sprintf("if j %% 2 == 0 {\nfmt.Println(\"e\", i, j, acc)\n}")
			case 6:
				st = fmt.Sprintf("if j > 0 {\n%s[i][j-1] ^= %s[i][j]\n}", m, m2)
			case 7:
				st = fmt.Sprintf("if acc %% 5 == 0 {\ncontinue\n}\nacc += %s[i][j]", m)
			case 8:
				if g.pct(30) {
					// The row header changes under the loop.
					st = fmt.Sprintf("if j == %d {\n%s[i] = make([]int, %s)\n}", r(3), m, bound("cols"))
				} else {
					st = fmt.Sprintf("%s[i][j] = acc %% 1000", m)
				}
			case 9:
				if g.pct(30) {
					st = fmt.Sprintf("if j == %d {\ng.cells = append(g.cells, %d)\n}", r(3), r(9))
				} else {
					st = fmt.Sprintf("acc += len(%s[i]) * len(g.cells)", m)
				}
			case 10:
				k := g.name("k")
				st = fmt.Sprintf("for %s := 0; %s < %s; %s++ {\n%s[i][j] += %s[i][%s] * %s[%s %% rows][j]\n}", k, k, bound("cols"), k, m, m2, k, mat(), k)
			default:
				st = fmt.Sprintf("%s[i][j] += a[j] * %s[i][0]", m, m2)
			}
			body = append(body, st)
		}
		j := fmt.Sprintf("for j := %d; j < %s; j++ {\n%s\n}\n", r(2), bound("cols"), strings.Join(body, "\n"))
		if g.pct(25) {
			j += fmt.Sprintf("acc += %s[i][%s]\n", mat(), pick(g, []string{"0", "cols-1", "i % cols"}))
		}
		b.WriteString(outer + j + "}\nfmt.Println(acc)\n")
	}
	b.WriteString("fmt.Println(acc, x, y, z, a, g.cells)\n}\n")
	return s(b.String())
}
