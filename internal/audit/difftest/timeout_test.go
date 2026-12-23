package difftest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// CIR-006: two runs that both hang must never compare equal. A timeout is an
// Err, not an output string, whatever AllowExit says.
func TestHarnessTimeoutIsAnError(t *testing.T) {
	const hang = `package main

import "fmt"

func main() {
	b := make([]byte, 64)
	b[0] = 7
	fmt.Println(b[0])
	for i := 0; i >= 0; i++ {
	}
}
`
	for _, allow := range []bool{false, true} {
		h := &Harness{Golife: golifeBin, Timeout: 2 * time.Second, Reps: 2, AllowExit: allow}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		r := h.Check(ctx, t.TempDir(), hang)
		cancel()
		if r.Err == "" {
			t.Errorf("AllowExit=%v: Err is empty after two hanging runs (Mismatch=%v StockOut=%q)", allow, r.Mismatch, r.StockOut)
			continue
		}
		if !strings.Contains(r.Err, "timed out") {
			t.Errorf("AllowExit=%v: Err = %q, want it to name the timeout", allow, r.Err)
		}
	}
}

// A rewritten program that hits the time limit fails like any divergence, but
// the result must tell it from a change of output. A stub golife replaces the
// program with a fixed one.
func TestRewrittenTimeoutIsToldFromOtherOutput(t *testing.T) {
	const stub = `#!/bin/sh
while [ $# -gt 0 ]; do
	case $1 in -dir) dir=$2 ;; -out) out=$2 ;; esac
	shift
done
mkdir -p "$out"
cat > "$out/main.go" <<'EOF'
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println(7)
	%s
	os.Exit(0)
}
EOF
printf '{"Replace":{"%%s/main.go":"%%s/main.go"}}' "$dir" "$out" > "$out/overlay.json"
echo '{"transformed":1,"rejected":0,"sites":[]}'
`
	const src = "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(7) }\n"
	for _, c := range []struct {
		name, body         string
		diverged, timedOut bool
	}{
		{"same", "", false, false},
		{"other output", "fmt.Println(8)", true, false},
		{"own exit", "os.Exit(3)", true, false},
		{"hang", "for i := 0; i >= 0; i++ {\n\t}", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			golife := filepath.Join(dir, "golife")
			if err := os.WriteFile(golife, []byte(fmt.Sprintf(stub, c.body)), 0o755); err != nil {
				t.Fatal(err)
			}
			h := &Harness{Golife: golife, Timeout: 5 * time.Second, Reps: 2}
			r := h.CheckReuse(context.Background(), filepath.Join(dir, "w"), src, nil)
			if r.Err != "" || r.Diverged != c.diverged || r.TimedOut != c.timedOut {
				t.Errorf("err=%q diverged=%v timedOut=%v, want %v and %v (rewritten %q)", r.Err, r.Diverged, r.TimedOut, c.diverged, c.timedOut, r.Rewritten)
			}
		})
	}
}

// Slot reuse is off by default: golife declines every slot site unless
// ALLOY_UNSAFE_SLOTS=1. The wrapper stands for that golife and records what
// each run was given: only the families with -slots may get the permission.
func TestOnlySlotFamiliesPermitSlots(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv("ALLOY_UNSAFE_SLOTS", "")
	dir := t.TempDir()
	log, wrapper := filepath.Join(dir, "log"), filepath.Join(dir, "golife")
	script := fmt.Sprintf("#!/bin/sh\necho \"[$ALLOY_UNSAFE_SLOTS]\" >> %q\nexec %q \"$@\"\n", log, golifeBin)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h := &Harness{Golife: wrapper, Timeout: 10 * time.Second, Reps: 1}
	for _, name := range []string{"slots", "combinedslots", "combined", "bytes"} {
		os.Remove(log)
		prof := FlagProfileByName(name)
		r := h.CheckReuse(context.Background(), filepath.Join(dir, name), (&FlagProgram{Profile: prof}).Render(), prof.Flags)
		if r.Err != "" || r.Diverged {
			t.Fatalf("%s: err=%q diverged=%v", name, r.Err, r.Diverged)
		}
		slot := false
		for _, s := range r.Sites {
			slot = slot || s.Strategy() == "slot"
		}
		want := "[]\n"
		if prof.OffByDefault() {
			want = "[1]\n"
		}
		got, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want || slot != prof.OffByDefault() {
			t.Errorf("%s: golife ran with ALLOY_UNSAFE_SLOTS=%q, want %q; slot sites: %v", name, got, want, slot)
		}
	}
}

// A fault seed must not switch slot reuse on either. force_slot ignores the
// verdict of the slot analysis, which also says that the strategy is disabled.
func TestFaultSeedsLeaveSlotsSwitchedOff(t *testing.T) {
	if testing.Short() {
		t.Skip("runs golife")
	}
	prof := FlagProfileByName("slots")
	dir := t.TempDir()
	src := (&FlagProgram{Profile: prof, Body: []string{"kept = append(kept, c.slots[i%4])"}}).Render()
	if err := WriteProgram(dir, src); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		env, seed string
		rewritten bool
	}{
		{"", "force_slot", false}, {"true", "force_slot", false}, {"", "no_zero", false},
		{"1", "force_slot", true}, // the positive control
	} {
		env := append([]string{"ALLOY_UNSAFE_SLOTS=" + c.env}, toolEnv...)
		out, stderr, err := run(context.Background(), dir, env, golifeBin, "reuse", "-format=json", "-slots", "-fault-seed="+c.seed, ".")
		var rep struct {
			Sites []ReuseSite `json:"sites"`
		}
		if err == nil {
			err = json.Unmarshal([]byte(out), &rep)
		}
		if err != nil {
			t.Fatalf("%+v: %v\n%s", c, err, stderr)
		}
		slots, rewritten := 0, false
		for _, s := range rep.Sites {
			if s.Strategy() != "slot" {
				continue
			}
			slots++
			rewritten = rewritten || s.Transformed
			if !c.rewritten && !strings.HasPrefix(s.Reason, "strategy_disabled:") {
				t.Errorf("%+v: %s declined for %q, want strategy_disabled", c, s.Position, s.Reason)
			}
		}
		if slots == 0 || rewritten != c.rewritten {
			t.Errorf("%+v: %d slot sites, rewritten: %v", c, slots, rewritten)
		}
	}
}
