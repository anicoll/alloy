package difftest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ReuseResult is the outcome of differential execution of one program
// through `golife reuse`.
type ReuseResult struct {
	Flags       []string
	Transformed int
	Rejected    int
	Stock       string
	Rewritten   string
	Diverged    bool
	Err         string
	ToolOut     string
}

// reuseSummary matches the summary line of `golife reuse`, with or without
// the "(N conditional on trusted assumptions)" clause. A run whose output has
// no summary is an error: silently reading it as zero transformed sites would
// skip the differential comparison.
var reuseSummary = regexp.MustCompile(`golife reuse: (\d+) transformed(?: \([^)]*\))?, (\d+) rejected`)

// CheckReuse runs the program stock and through golife reuse with flags,
// and compares behaviour.
func (h *Harness) CheckReuse(ctx context.Context, work, src string, flags []string) *ReuseResult {
	res := &ReuseResult{Flags: flags}
	orig := filepath.Join(work, "orig")
	if err := WriteProgram(orig, src); err != nil {
		res.Err = err.Error()
		return res
	}
	stock, err := h.buildRun(ctx, work, src, "orig")
	if err != nil {
		res.Err = "stock: " + err.Error()
		return res
	}
	res.Stock = stock
	if strings.HasPrefix(stock, "NONDET:") || strings.Contains(stock, "EXIT:") {
		res.Err = "stock nondeterministic or failing: " + firstLines(stock, 3)
		return res
	}
	out := filepath.Join(work, "rewrite")
	args := append([]string{"reuse", "-dir", orig, "-out", out}, flags...)
	args = append(args, ".")
	so, se, err := run(ctx, orig, nil, h.Golife, args...)
	res.ToolOut = so
	if err != nil {
		res.Err = "golife reuse: " + err.Error() + ": " + firstLines(se, 3)
		return res
	}
	m := reuseSummary.FindStringSubmatch(so)
	if m == nil {
		res.Err = "golife reuse: no summary line in output: " + firstLines(so, 3)
		return res
	}
	res.Transformed, _ = strconv.Atoi(m[1])
	res.Rejected, _ = strconv.Atoi(m[2])
	if res.Transformed == 0 {
		return res
	}
	bin := filepath.Join(work, "rewritten.bin")
	if _, se, err := run(ctx, orig, nil, "go", "build", "-overlay", filepath.Join(out, "overlay.json"), "-o", bin, "."); err != nil {
		res.Err = "rewritten build: " + firstLines(se, 4)
		return res
	}
	var outs []string
	for i := 0; i < h.Reps; i++ {
		rctx, cancel := context.WithTimeout(ctx, h.Timeout)
		o, e, err := run(rctx, orig, nil, bin)
		cancel()
		if err != nil {
			o += "EXIT:" + err.Error() + " " + firstLines(e, 3)
		}
		outs = append(outs, o)
	}
	res.Rewritten = outs[0]
	for _, o := range outs {
		if o != stock {
			res.Rewritten = o
			res.Diverged = true
			break
		}
	}
	_ = fmt.Sprint
	_ = os.Stderr
	return res
}
