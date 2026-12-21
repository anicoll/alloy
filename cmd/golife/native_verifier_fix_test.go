package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"strings"
	"testing"
)

// REPRO-OWN-001: a program that exits through os.Exit must still report.
func TestNativeOSExitStillReports(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, name := range []string{"osexit", "osexit_control"} {
		out := runNative(t, bin, fixtureDir("native_osexit", name), nil)
		if !strings.Contains(out, "use_after_free") {
			t.Errorf("%s: want the use_after_free report, got:\n%s", name, out)
		}
		if strings.Contains(out, "no violations observed") {
			t.Errorf("%s: claimed clean:\n%s", name, out)
		}
	}
}

// An exit the instrumentation cannot intercept must never read as clean.
func TestNativeMissingReportIsNotClean(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := fixtureDir("native_osexit", "syscall_exit")
	out, err := testexec.Command(bin, "run", "-shadow=native", "-dir", dir, ".").CombinedOutput()
	if err == nil {
		t.Errorf("want non-zero exit when no report was produced:\n%s", out)
	}
	if strings.Contains(string(out), "Analysis complete") || strings.Contains(string(out), "no violations observed in") {
		t.Errorf("claimed clean without a report:\n%s", out)
	}
	jout, _ := testexec.Command(bin, "run", "-shadow=native", "-format=json", "-dir", dir, ".").Output()
	var rep struct {
		Complete      bool `json:"complete"`
		ReportMissing bool `json:"report_missing"`
	}
	if err := json.Unmarshal(jout, &rep); err != nil {
		t.Fatalf("json: %v\n%s", err, jout)
	}
	if rep.Complete || !rep.ReportMissing {
		t.Errorf("want complete=false report_missing=true, got %+v", rep)
	}
}

// CC-009: a side-effecting channel operand is evaluated once.
func TestNativeChannelOperandEvaluatedOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	out := runNative(t, bin, fixtureDir("native_sync", "chan_operand_once"), nil)
	if !strings.Contains(out, "calls=3 v=1") {
		t.Errorf("want calls=3 (one per statement), got:\n%s", out)
	}
}

// VER-003: verify -differential -format=json exits non-zero when ok=false.
func TestVerifyDifferentialJSONExitStatus(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "adversarial", "surviving_subslice")
	out, err := testexec.Command(bin, "verify", "-differential", "-format=json", "-dir", dir, ".").Output()
	var rep struct {
		OK bool `json:"ok"`
	}
	if jerr := json.Unmarshal(out, &rep); jerr != nil {
		t.Fatalf("json: %v\n%s", jerr, out)
	}
	if rep.OK {
		t.Skip("fixture no longer fails differential verification")
	}
	if err == nil {
		t.Fatalf("ok=false but exit status 0")
	}
}

// N-1: receives in expression positions must not desynchronise the channel
// clocks; the unordered release is found (it was a false clean).
func TestNativeReceiveFormsKeepChannelClocksInStep(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, name := range []string{"n1_desync_ifrecv", "n1_desync_return", "n1_recv_expr3", "n1_desync_rangeparam", "n1_desync_selrecv"} {
		out := runNative(t, bin, fixtureDir("native_sync", name), nil)
		if !strings.Contains(out, "unsynchronized_release") {
			t.Errorf("%s: false clean:\n%s", name, out)
		}
	}
}

// N-2: TryLock is a visible gap.
func TestNativeTryLockIsGap(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	out := runNative(t, bin, fixtureDir("native_sync", "n1_try_lock"), nil)
	if !strings.Contains(out, "TryLock: conditional lock acquisition not tracked") {
		t.Errorf("no TryLock gap:\n%s", out)
	}
}

// reflect channel operations are neither instrumented nor modelled: they
// shift the send/receive pairing, so the run must never be complete.
func TestNativeReflectChannelOpsAreGaps(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, name := range []string{"n1r2_t2_S_refl", "n1r2_t2_S_reflsel", "n1r2_t1_R_reflrecv", "n1r2_t1_R_reflsel", "n1r3_v3b_dotselect", "n1r3_v5_methodbyname"} {
		out, _ := testexec.Command(bin, "run", "-shadow=native", "-plan=scope", "-format=json", "-dir", fixtureDir("native_sync", name), ".").Output()
		var rep struct {
			Complete bool     `json:"complete"`
			Gaps     []string `json:"gaps"`
		}
		if err := json.Unmarshal(out, &rep); err != nil {
			t.Fatalf("%s: json: %v\n%s", name, err, out)
		}
		found := false
		for _, g := range rep.Gaps {
			found = found || strings.Contains(g, "program imports reflect")
		}
		if rep.Complete || !found {
			t.Errorf("%s: want complete=false with a reflect gap, got complete=%v gaps=%v", name, rep.Complete, rep.Gaps)
		}
	}
}
