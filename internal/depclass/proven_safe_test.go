package depclass_test

import (
	"encoding/json"
	"testing"

	"github.com/anicoll/alloy/internal/depclass"
)

// #121 R1: proven_safe overstates, so the JSON says what it really means. The
// deprecated key keeps its value until it is removed.
func TestProvenSafeIsQualified(t *testing.T) {
	var sites []depclass.SiteClass
	for _, app := range []string{"app_kinds", "app_borrow", "app_shapes", "app_ownalloc", "app_alias"} {
		sites = append(sites, classify(t, app, deps)...)
	}
	accepted := 0
	for _, s := range sites {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		old, ok := m["proven_safe"].(bool)
		if !ok {
			t.Fatalf("proven_safe must be kept: %s", b)
		}
		if got, ok := m["checker_accepted"].(bool); !ok || got != old {
			t.Fatalf("checker_accepted must equal proven_safe: %s", b)
		}
		if got, ok := m["independently_checked"].(bool); !ok || got {
			t.Fatalf("independently_checked must be false: %s", b)
		}
		if old {
			accepted++
		}
	}
	if accepted == 0 {
		t.Fatal("fixture has no accepted site; the equality check is vacuous")
	}
}
