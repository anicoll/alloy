package driver

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

func TestTokenRoundTrip(t *testing.T) {
	for _, c := range []struct {
		seed uint64
		tape []uint64
	}{
		{0, nil},
		{0, []uint64{}},
		{7, []uint64{0, 1, 300, 1 << 62}},
		{^uint64(0), []uint64{5}},
	} {
		token := EncodeToken(c.seed, c.tape)
		if !strings.HasPrefix(token, "at1_") {
			t.Errorf("token %q lacks the at1_ prefix", token)
		}
		seed, tape, err := DecodeToken(token)
		if err != nil {
			t.Fatalf("token %q: %v", token, err)
		}
		if seed != c.seed || !slices.Equal(tape, c.tape) {
			t.Errorf("token %q decoded to seed %d tape %v, want %d %v", token, seed, tape, c.seed, c.tape)
		}
	}
}

func TestTokenRefusals(t *testing.T) {
	v2 := "at1_" + base64.RawURLEncoding.EncodeToString([]byte{2, 0, 0})
	if _, _, err := DecodeToken(v2); err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Errorf("version 2 token: err = %v, want it to name version 2", err)
	}
	if _, _, err := DecodeToken("nope"); err == nil || !strings.Contains(err.Error(), "prefix") {
		t.Errorf("bad prefix: err = %v, want a prefix complaint", err)
	}
	short := "at1_" + base64.RawURLEncoding.EncodeToString([]byte{1})
	if _, _, err := DecodeToken(short); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Errorf("short token: err = %v, want truncated", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(EncodeToken(3, []uint64{9}), "at1_"))
	long := "at1_" + base64.RawURLEncoding.EncodeToString(append(raw, 0))
	if _, _, err := DecodeToken(long); err == nil {
		t.Errorf("token with trailing data decoded cleanly")
	}
}

// The fake run reads a tape the way Tape.List(12, Int(0,9)) draws: a
// length, then that many elements, zero past the end.
func fakeList(tape []uint64) []uint64 {
	draw := func(i int) uint64 {
		if i < len(tape) {
			return tape[i]
		}
		return 0
	}
	n := int(draw(0) % 13)
	xs := make([]uint64, n)
	for i := range xs {
		xs[i] = draw(1+i) % 10
	}
	return xs
}

func TestShrinkToTwo(t *testing.T) {
	run := func(tape []uint64) (bool, string, string) {
		seen := map[uint64]bool{}
		for _, v := range fakeList(tape) {
			if seen[v] {
				return true, "repeated element", ""
			}
			seen[v] = true
		}
		return false, "", ""
	}
	start := []uint64{8, 5, 1, 5, 2, 3, 4, 6, 7}
	if failed, _, _ := run(start); !failed {
		t.Fatal("start tape does not fail")
	}
	shrunk, accepted := shrinkTape(run, slices.Clone(start), "repeated element")
	if accepted == 0 {
		t.Errorf("nothing shrank: %v", shrunk)
	}
	xs := fakeList(shrunk)
	if len(xs) != 2 {
		t.Errorf("shrunk tape %v gives list %v, want two elements", shrunk, xs)
	}
	if failed, sig, _ := run(shrunk); !failed || sig != "repeated element" {
		t.Errorf("shrunk tape %v: failed %v sig %q", shrunk, failed, sig)
	}
}

func TestInputState(t *testing.T) {
	// Each input draws from its state in steps of the splitmix64 increment, so
	// inputs share draws only if their states are a few steps apart.
	var states []uint64
	for _, seed := range []uint64{0, 7, 8} {
		for i := range 1000 {
			states = append(states, inputState(seed, i))
		}
	}
	gamma := uint64(0x9E3779B97F4A7C15)
	seen := map[uint64]bool{}
	for _, s := range states {
		for k := range uint64(256) {
			if seen[s+k*gamma] || seen[s-k*gamma] {
				t.Fatalf("two inputs overlap within %d draws", k)
			}
		}
		seen[s] = true
	}
	if inputState(7, 3) != inputState(7, 3) {
		t.Error("same seed and index gave different states")
	}
}
