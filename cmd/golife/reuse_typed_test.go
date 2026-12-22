package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type typedSiteOut struct {
	Function, Reason, Kind, Assumption string
	Transformed                        bool
	RetainedFields                     []string `json:"retained_fields"`
}

func typedReuse(t *testing.T, bin string, args ...string) (map[string]typedSiteOut, int) {
	t.Helper()
	dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "typed_reuse"))
	all := append([]string{"reuse", "-format=json", "-dir", dir}, args...)
	all = append(all, ".")
	cmd := testexec.Command(bin, all...)
	raw, err := cmd.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		return nil, code
	}
	var rep struct{ Sites []typedSiteOut }
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	out := map[string]typedSiteOut{}
	for _, s := range rep.Sites {
		if strings.HasPrefix(s.Kind, "typed_") {
			out[s.Function] = s
		}
	}
	return out, 0
}

// golife reuse -typed through the real binary: decode loops need the
// decoder assumption; a record the stock compiler already keeps on the stack
// is left alone (only benefit beyond stock Go counts) unless asked; the
// analysis' declines are reported per site.
func TestReuseTypedEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	bin := buildGolife(t)
	without, _ := typedReuse(t, bin, "-typed")
	if s := without["DecodeVar"]; s.Transformed || !strings.Contains(s.Reason, "decoder_no_retain") {
		t.Errorf("without -trust-decoders a decode loop stays: %+v", s)
	}
	sites, _ := typedReuse(t, bin, "-typed", "-trust-decoders")
	if !sites["ChildEscapes"].Transformed {
		t.Errorf("ChildEscapes must be transformed: %+v", sites["ChildEscapes"])
	}
	// A loop that calls json.Unmarshal is declined even with -trust-decoders:
	// the decoder may call a user method that re-enters the function, and
	// the re-entry proof only admits calls it can show are leaves (#92 RT-002).
	for _, fn := range []string{"DecodeVar", "DecodeLit"} {
		if s := sites[fn]; s.Transformed || !strings.Contains(s.Reason, "retained_across_unproven_call") {
			t.Errorf("%s must be declined by the re-entry proof: %+v", fn, s)
		}
	}
	if s := sites["Confined"]; s.Transformed || !strings.Contains(s.Reason, "already keeps this allocation off the heap") {
		t.Errorf("a stack-allocated record gains nothing: %+v", s)
	}
	for fn, want := range map[string]string{"Retained": "alias_stored", "InteriorEscapes": "alias_stored", "DecodeCustom": "custom_decoder", "WithMutex": "synchronization_primitive", "WithChan": "channel", "Finalized": "finalizer"} {
		if s := sites[fn]; s.Transformed || !strings.Contains(s.Reason, want) {
			t.Errorf("%s must be rejected citing %q: %+v", fn, want, s)
		}
	}
	forced, _ := typedReuse(t, bin, "-typed", "-typed-escape=false")
	if !forced["Confined"].Transformed {
		t.Errorf("-typed-escape=false transforms stack-allocated sites too: %+v", forced["Confined"])
	}
	if _, code := typedReuse(t, bin, "-typed-seed=nonsense"); code != 2 {
		t.Errorf("an unknown seed must exit 2, got %d", code)
	}
	if _, code := typedReuse(t, bin, "-typed", "-engine=legacy"); code != 2 {
		t.Errorf("-engine must exit 2: the legacy engine was removed (#118), got %d", code)
	}
	seeded, _ := typedReuse(t, bin, "-typed-seed=force_lifetime", "-trust-decoders")
	if !seeded["Retained"].Transformed {
		t.Errorf("the force_lifetime seed transforms a site the analysis declined: %+v", seeded["Retained"])
	}
}

// -stack-filter is the accurate name for -typed-escape, which stays as an
// alias (#121).
func TestReuseStackFilterAlias(t *testing.T) {
	bin := buildGolife(t)
	forced, _ := typedReuse(t, bin, "-typed", "-stack-filter=false")
	if !forced["Confined"].Transformed {
		t.Errorf("-stack-filter=false transforms stack-allocated sites too: %+v", forced["Confined"])
	}
}
