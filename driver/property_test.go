package driver

import (
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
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
		token := EncodeToken("TestX", c.seed, c.tape)
		if !strings.HasPrefix(token, "at1_") {
			t.Errorf("token %q lacks the at1_ prefix", token)
		}
		name, seed, tape, err := DecodeToken(token)
		if err != nil {
			t.Fatalf("token %q: %v", token, err)
		}
		if name != "TestX" || seed != c.seed || !slices.Equal(tape, c.tape) {
			t.Errorf("token %q decoded to seed %d tape %v, want %d %v", token, seed, tape, c.seed, c.tape)
		}
	}
}

func TestTokenRefusals(t *testing.T) {
	refused := func(name, token, why string) {
		t.Helper()
		if _, _, _, err := DecodeToken(token); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: err = %v, want %q", name, err, why)
		}
	}
	token := func(payload ...byte) string { return "at1_" + base64.RawURLEncoding.EncodeToString(payload) }
	summed := func(payload ...byte) string {
		return token(binary.LittleEndian.AppendUint32(payload, crc32.ChecksumIEEE(payload))...)
	}
	refused("version 1", token(1, 0, 0), "version 1")
	refused("version 3", token(3, 0, 0), "version 3")
	refused("bad prefix", "nope", "prefix")
	refused("short", token(2), "truncated")
	refused("name past the end", summed(2, 9, 'x'), "truncated")
	refused("trailing data", summed(2, 1, 'x', 0, 0, 0), "trailing")
	good := EncodeToken("TestX", 3, []uint64{9, 1 << 50, 7})
	// Any one character mistyped, or left out at the end.
	for i := len("at1_"); i < len(good); i++ {
		refused("cut", good[:i], "replay token")
		for _, c := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_" {
			if byte(c) != good[i] {
				refused("mistyped", good[:i]+string(c)+good[i+1:], "replay token")
			}
		}
	}
}

func TestStripValues(t *testing.T) {
	for _, c := range [][2]string{
		{`got 2bd at add 0x1f, ff`, `got # at add #, ff`},
		{`x is 672624, not -5 or 1.5e+09`, `x is #, not # or #`},
		{`got [1 2 [3]] want {a 1} ok false`, `got [] want {} ok #`},
		{`bad "a \" 1" in x2, can't`, `bad "" in x2, can't`},
		{`open [ and " stay 1`, `open [ and " stay #`},
	} {
		if got := stripValues(c[0]); got != c[1] {
			t.Errorf("stripValues(%q) = %q, want %q", c[0], got, c[1])
		}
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
