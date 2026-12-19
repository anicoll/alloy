// Command tmplrender is the template-rendering workload (issue #45 §8):
// text/template executes a pre-parsed template over generated data.
// Reflection, interface boxing and temporary buffers are allocated inside
// the standard library. Stock mode only.
package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/template"

	"github.com/anicoll/alloy/bench/internal/measure"
)

type item struct {
	Name  string
	Price float64
	Tags  []string
}

const body = `{{range .Items}}{{.Name}}: {{printf "%.2f" .Price}}{{range .Tags}} #{{.}}{{end}}
{{end}}total={{len .Items}}`

func main() {
	f := measure.Register()
	flag.Parse()
	if f.Mode != "stock" {
		panic("tmplrender has no hand-reuse variant: its allocations are inside text/template")
	}
	tpl := template.Must(template.New("t").Parse(body))
	r := measure.NewRand(f.Seed)
	items := make([]item, 24)
	for i := range items {
		items[i] = item{Name: fmt.Sprintf("item-%d", i), Price: float64(r.Next()%10000) / 100, Tags: strings.Fields("a b c")}
	}
	data := struct{ Items []item }{items}
	measure.Run("tmplrender", f, func(int) {
		for i := 0; i < 8; i++ {
			if err := tpl.Execute(io.Discard, data); err != nil {
				panic(err)
			}
		}
		measure.Mix(uint64(len(items)))
	})
}
