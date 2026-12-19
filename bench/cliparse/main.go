// Command cliparse is the short-lived CLI-processing workload (issue #45
// §8): per operation, a fresh flag set parses a generated argument list,
// then splits and matches the values. Allocations are inside flag, strings,
// strconv and regexp. Stock mode only.
package main

import (
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/anicoll/alloy/bench/internal/measure"
)

var shape = regexp.MustCompile(`^([a-z]+)-([0-9]+)$`)

func main() {
	f := measure.Register()
	flag.Parse()
	if f.Mode != "stock" {
		panic("cliparse has no hand-reuse variant: its allocations are inside the standard library")
	}
	r := measure.NewRand(f.Seed)
	measure.Run("cliparse", f, func(int) {
		for i := 0; i < 32; i++ {
			fs := flag.NewFlagSet("tool", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			n := fs.Int("n", 0, "count")
			name := fs.String("name", "", "name")
			list := fs.String("list", "", "comma list")
			verbose := fs.Bool("v", false, "verbose")
			args := []string{fmt.Sprintf("-n=%d", r.Next()%100), "-name=item-" + fmt.Sprint(r.Next()%50), "-list=a-1,b-2,c-3", "-v", "rest", "of", "args"}
			if err := fs.Parse(args); err != nil {
				panic(err)
			}
			total := *n
			for _, part := range strings.Split(*list, ",") {
				if m := shape.FindStringSubmatch(part); m != nil {
					total += len(m[1]) + len(m[2])
				}
			}
			if *verbose && shape.MatchString(*name) {
				total++
			}
			measure.Mix(uint64(total + fs.NArg()))
		}
	})
}
