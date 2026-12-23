package reuse

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/slotgen"
)

// Slot reuse needs an explicit yes. A report without a switch, or with a state
// that nobody knows, rewrites nothing.
func TestSlotReuseIsOffUnlessSwitchedOn(t *testing.T) {
	t.Parallel()
	prog, err := load.Load(load.Options{Dir: writeModule(t, slotProgram), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := slotgen.Analyse(prog, "test")
	for _, sw := range []*slotgen.Switch{nil, {}, {State: slotgen.StateDisabled}, {State: slotgen.StateUnsafe}} {
		rep.Switch = sw
		res, err := Transform(prog.Packages, Options{Slots: rep, MaxRetain: 64})
		if err != nil {
			t.Fatal(err)
		}
		on := sw != nil && sw.State == slotgen.StateUnsafe
		s := slotSite(res, "PutCopy")
		if s == nil || s.Transformed != on || !on && !strings.HasPrefix(s.Reason, slotgen.StrategyDisabled) || (len(res.Files) > 0) != on {
			t.Errorf("switch %+v: %+v, %d files", sw, s, len(res.Files))
		}
	}
}
