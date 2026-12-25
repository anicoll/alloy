package main

import (
	"math/rand"
	"regexp"
	"slices"
	"strings"
)

var (
	ident = regexp.MustCompile(`\b[vefxp][0-9]+\b`)
	decl  = regexp.MustCompile(`^(\w+) := `)
)

// Mutate breaks the discipline of a valid program a little: uses after moves,
// changes under borrows, borrows kept too long. Many results are invalid and
// must be rejected; the rest must still be safe.
func Mutate(r *rand.Rand, src string) string {
	head, body, _ := strings.Cut(src, "\nfunc f0() {\n")
	lines := strings.Split(body, "\n")
	for edits, tries := 1+r.Intn(2), 0; edits > 0 && tries < 200; tries++ {
		i := r.Intn(len(lines))
		l := lines[i]
		single := !strings.HasSuffix(l, "{") && !strings.HasPrefix(l, "}") && l != "" && !strings.Contains(l, "=>")
		switch r.Intn(6) {
		case 0: // do not clone
			if !strings.Contains(l, ".clone()") {
				continue
			}
			lines[i] = strings.Replace(l, ".clone()", "", 1)
		case 1: // a statement again, somewhere later
			if !single || decl.MatchString(l) {
				continue
			}
			j := min(i+1+r.Intn(8), len(lines)-1)
			lines = slices.Insert(lines, j, l)
		case 2: // a statement moved
			if !single {
				continue
			}
			j := max(0, min(i+r.Intn(13)-6, len(lines)-2))
			lines = slices.Delete(lines, i, i+1)
			lines = slices.Insert(lines, j, l)
		case 3: // another variable
			at := ident.FindAllStringIndex(l, -1)
			if len(at) == 0 {
				continue
			}
			x := at[r.Intn(len(at))]
			var seen []string
			for k := max(0, i-30); k < i; k++ {
				if m := decl.FindStringSubmatch(lines[k]); m != nil {
					seen = append(seen, m[1])
				}
			}
			if len(seen) == 0 {
				continue
			}
			lines[i] = l[:x[0]] + seen[r.Intn(len(seen))] + l[x[1]:]
		case 4: // a use of something declared earlier, out of the blue
			var seen []string
			for k := max(0, i-30); k < i; k++ {
				if m := decl.FindStringSubmatch(lines[k]); m != nil {
					seen = append(seen, m[1])
				}
			}
			if len(seen) == 0 || !single {
				continue
			}
			v := seen[r.Intn(len(seen))]
			u := seen[r.Intn(len(seen))]
			add := []string{
				"fmt.Println(" + v + ")",
				v + " = " + u,
				"w" + v + " := " + v + "\n_ = w" + v,
				"w" + v + " := own func() {\nfmt.Println(" + v + ")\n}\nw" + v + "()",
				"go func() {\nfmt.Println(" + v + ")\n}()",
				"defer fmt.Println(" + v + ")",
				v + ".clear()",
				u + ".append(" + v + ")",
				"push_int(" + v + ", 1)",
				v + " = []int{1, 2, 3, 4, 5, 6, 7, 8, 9}",
			}[r.Intn(10)]
			lines = slices.Insert(lines, i, add)
		default: // an owning closure that borrows, or the other way round
			if strings.Contains(l, "own func") && r.Intn(2) == 0 {
				lines[i] = strings.Replace(l, "own func", "func", 1)
			} else if strings.Contains(l, ":= func(") {
				lines[i] = strings.Replace(l, ":= func(", ":= own func(", 1)
			} else if strings.Contains(l, "move(") {
				lines[i] = strings.Replace(l, "move(", "(", 1)
			} else {
				continue
			}
		}
		edits--
	}
	return head + "\nfunc f0() {\n" + strings.Join(lines, "\n")
}
