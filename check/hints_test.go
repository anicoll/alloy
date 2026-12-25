package check

import (
	"strings"
	"testing"
)

// What a message suggests, for mistakes that Go programmers make.
func TestHints(t *testing.T) {
	const shape = `type V enum { Nil; Text([]string) }
`
	for _, c := range []struct{ src, msg, help string }{
		{`	a := []int{1}
	fmt.Println(a == a)`,
			"[]int can't be compared with ==", "use slices.Equal(a, b)"},
		{shape + `func main() {
	v := V.Text([]string{"a"})
	match v {
		Text(s) => { keep := [][]string{s}; fmt.Println(keep) }
		_ => {}
	}
}`,
			"a list element needs to own it", "match on move(v) to take its parts"},
		// What is only borrowed can't be moved.
		{shape + `func f(v V) {
	match v {
		Text(s) => { keep := [][]string{s}; fmt.Println(keep) }
		_ => {}
	}
}
func main() { f(V.Nil) }`,
			"a list element needs to own it", "write s.clone() to get a copy of your own"},
		{`	w := []string{"b"}
	k := func() []string { return w }
	fmt.Println(k())`,
			"w was captured by this closure, which only borrows it, but the result of the function needs to own it", "write w.clone()"},
	} {
		_, got := checkSrc(t, "t.alloy", program(c.src))
		if strings.Count(got, "error: ") != 1 || !strings.Contains(got, c.msg) || !strings.Contains(got, c.help) ||
			strings.Contains(got, "move(v)") != strings.Contains(c.help, "move(v)") {
			t.Errorf("%s\ngot  %s\nwant %s\nhelp %s", c.src, got, c.msg, c.help)
		}
	}
}
