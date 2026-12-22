package attribution

import (
	"strings"
	"testing"

	"github.com/google/pprof/profile"
)

// PERF-004: only a period of 1 is exact.
func TestSamplingWarning(t *testing.T) {
	for period, want := range map[int64]string{1: "", 524288: "524288 bytes", 0: "no sampling period"} {
		p := &profile.Profile{
			SampleType: []*profile.ValueType{{Type: "alloc_objects"}, {Type: "alloc_space"}},
			Period:     period,
		}
		rep, err := FromProfile(p, "t", Options{})
		if err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		WriteText(&text, rep)
		if got := rep.SamplingWarning; (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("period %d: warning %q", period, got)
		}
		if strings.Contains(text.String(), "WARNING") != (want != "") {
			t.Errorf("period %d: text\n%s", period, text.String())
		}
	}
}
