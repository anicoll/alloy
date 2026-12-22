package difftest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// ReuseSite is the part of a `golife reuse` site report the harness reads.
type ReuseSite struct {
	Position    string `json:"position"`
	Function    string `json:"function"`
	Kind        string `json:"kind"`
	Var         string `json:"var"`
	Region      string `json:"region"`
	Transformed bool   `json:"transformed"`
	Reason      string `json:"reason"`
}

// Strategy names the rewrite that decided the site.
func (s ReuseSite) Strategy() string {
	switch {
	case s.Region != "":
		return "region"
	case s.Kind != "":
		return s.Kind
	}
	return "buffer"
}

// Holds reports whether the site is the storage behind expr, a target of a
// flag profile. The slot rewrite names the local of the storing method, so
// any slot site stands for the container.
func (s ReuseSite) Holds(expr string) bool {
	if expr == "c" || strings.HasPrefix(expr, "c.slots") {
		return s.Strategy() == "slot"
	}
	return s.Var == expr
}

// ReuseResult is the outcome of differential execution of one program
// through `golife reuse`.
type ReuseResult struct {
	Flags       []string
	Transformed int
	Rejected    int
	Sites       []ReuseSite
	Stock       string
	Rewritten   string
	Diverged    bool
	// TimedOut says that Diverged rests on the time limit alone: the rewritten
	// program was killed at Harness.Timeout. That is a hang, or a machine too
	// loaded to judge.
	TimedOut bool
	// Compiled reports that the stock program built and ran cleanly.
	Compiled bool
	Err      string
	ToolOut  string
}

// unsafeSlots permits -slots, which golife switches off by default: without it
// every slot site is declined by name. It is for verification only. A golife
// from before that change ignores it.
const unsafeSlots = "ALLOY_UNSAFE_SLOTS=1"

// golifeEnv is what golife's environment needs beyond the harness's own. Only a
// run with -slots gets the permission, so no other family can rewrite a slot
// by accident.
func golifeEnv(flags []string) []string {
	if usesSlots(flags) {
		return append([]string{unsafeSlots}, toolEnv...)
	}
	return toolEnv
}

func usesSlots(flags []string) bool { return slices.Contains(flags, "-slots") }

// CheckReuse runs the program stock and through golife reuse with flags,
// and compares behaviour. A run whose report cannot be read is an error:
// silently reading it as zero transformed sites would skip the comparison
// (it did between #124 and #120's follow-up). A rewritten program that times
// out or is killed counts as a divergence, since the stock program finished;
// TimedOut tells the first from a difference in output. A golife that does
// not finish within BuildTimeout is an error.
func (h *Harness) CheckReuse(ctx context.Context, work, src string, flags []string) *ReuseResult {
	res := &ReuseResult{Flags: flags}
	orig := filepath.Join(work, "orig")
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
	res.Compiled = true
	out := filepath.Join(work, "rewrite")
	args := append([]string{"reuse", "-format=json", "-dir", orig, "-out", out}, flags...)
	args = append(args, ".")
	gctx, gcancel := context.WithTimeout(ctx, BuildTimeout)
	so, se, err := run(gctx, orig, golifeEnv(flags), h.Golife, args...)
	timedOut := gctx.Err() != nil
	gcancel()
	res.ToolOut = so
	if err != nil && timedOut {
		res.Err = fmt.Sprintf("golife reuse: timed out after %v", BuildTimeout)
		return res
	}
	if err != nil {
		res.Err = "golife reuse: " + err.Error() + ": " + firstLines(se, 3)
		return res
	}
	var rep struct {
		Transformed *int        `json:"transformed"`
		Rejected    *int        `json:"rejected"`
		Sites       []ReuseSite `json:"sites"`
	}
	if err := json.Unmarshal([]byte(so), &rep); err != nil || rep.Transformed == nil || rep.Rejected == nil {
		res.Err = "golife reuse: unreadable report: " + firstLines(so, 3)
		return res
	}
	res.Transformed, res.Rejected, res.Sites = *rep.Transformed, *rep.Rejected, rep.Sites
	if res.Transformed == 0 {
		return res
	}
	bin := filepath.Join(work, "rewritten.bin")
	bctx, bcancel := context.WithTimeout(ctx, BuildTimeout)
	_, se, err = run(bctx, orig, toolEnv, "go", "build", "-overlay", filepath.Join(out, "overlay.json"), "-o", bin, ".")
	bcancel()
	if err != nil {
		res.Err = "rewritten build: " + firstLines(se, 4)
		return res
	}
	for i := 0; i < h.Reps; i++ {
		rctx, cancel := context.WithTimeout(ctx, h.Timeout)
		o, e, err := run(rctx, orig, nil, bin)
		expired := rctx.Err() != nil
		cancel()
		if err != nil {
			var ee *exec.ExitError
			exited := errors.As(err, &ee)
			if expired && !(exited && ee.Exited()) {
				res.Rewritten = o + fmt.Sprintf("TIMEOUT: killed after %v", h.Timeout)
				res.Diverged, res.TimedOut = true, true
				return res
			}
			if !exited {
				res.Err = "rewritten run: " + err.Error()
				return res
			}
			o += "EXIT:" + err.Error() + " " + firstLines(e, 3)
		}
		if i == 0 || o != stock {
			res.Rewritten = o
		}
		if o != stock {
			res.Diverged = true
			return res
		}
	}
	return res
}
