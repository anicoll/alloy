package main

import "testing"

// A send inside a clause or labeled loop must be stamped: without it the
// later receive is paired with the goroutine's send and the run is falsely
// clean (#121).
func TestSendInsideClauseIsNotFalselyClean(t *testing.T) {
	bin := buildGolife(t)
	for _, name := range []string{"switch", "labeled", "typeswitch"} {
		t.Run(name, func(t *testing.T) {
			r := runNativeFixture(t, bin, fixtureDir("native_clause_sync", name), 4)
			if !r.has("unsynchronized_release") {
				t.Error(r.diagnose("unsynchronized_release"))
			}
		})
	}
}
