package driver

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Replay tokens carry one property-check failure: the scheduler seed it
// needs and the tape of draws that produced it. The token is the prefix
// at1_ plus base64 URL encoding (no padding) of a version byte, the seed
// as a varint, the draw count as a varint, then each draw as a varint.
const (
	replayPrefix  = "at1_"
	replayVersion = 1
)

// EncodeToken packs seed and tape into one replay token.
func EncodeToken(seed uint64, tape []uint64) string {
	var buf []byte
	buf = append(buf, replayVersion)
	var tmp [binary.MaxVarintLen64]byte
	put := func(v uint64) {
		n := binary.PutUvarint(tmp[:], v)
		buf = append(buf, tmp[:n]...)
	}
	put(seed)
	put(uint64(len(tape)))
	for _, d := range tape {
		put(d)
	}
	return replayPrefix + base64.RawURLEncoding.EncodeToString(buf)
}

// DecodeToken unpacks a replay token. Errors name what is wrong: a bad
// prefix, an unsupported version, or a payload cut short.
func DecodeToken(s string) (seed uint64, tape []uint64, err error) {
	if !strings.HasPrefix(s, replayPrefix) {
		return 0, nil, fmt.Errorf("replay token %q: want the %s prefix", s, replayPrefix)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, replayPrefix))
	if err != nil {
		return 0, nil, fmt.Errorf("replay token: bad encoding: %v", err)
	}
	if len(raw) == 0 {
		return 0, nil, errors.New("replay token: truncated payload")
	}
	if raw[0] != replayVersion {
		return 0, nil, fmt.Errorf("replay token: unsupported version %d", raw[0])
	}
	rest := raw[1:]
	read := func() (uint64, bool) {
		v, n := binary.Uvarint(rest)
		if n <= 0 {
			return 0, false
		}
		rest = rest[n:]
		return v, true
	}
	truncated := errors.New("replay token: truncated payload")
	seed, ok := read()
	if !ok {
		return 0, nil, truncated
	}
	count, ok := read()
	if !ok {
		return 0, nil, truncated
	}
	// Every draw takes at least one byte, so a count past the bytes left
	// is a cut-short payload, not a huge allocation.
	if count > uint64(len(rest)) {
		return 0, nil, truncated
	}
	tape = make([]uint64, 0, count)
	for i := uint64(0); i < count; i++ {
		v, ok := read()
		if !ok {
			return 0, nil, truncated
		}
		tape = append(tape, v)
	}
	if len(rest) > 0 {
		return 0, nil, errors.New("replay token: trailing data")
	}
	return seed, tape, nil
}

// searchTape makes the tape for search input i under seed: 64 draws from
// a splitmix64 mixer, so the same seed tries the same inputs on any
// machine.
func searchTape(seed uint64, i int) []uint64 {
	state := seed + 0x9E3779B97F4A7C15*uint64(i+1)
	tape := make([]uint64, 64)
	for j := range tape {
		state += 0x9E3779B97F4A7C15
		z := state
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E9B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		tape[j] = z ^ (z >> 31)
	}
	return tape
}

const maxShrinkAttempts = 512

// shrinkTape shrinks a failing tape by trying removals, then lowering
// draws toward 0. A candidate counts only when run reports it failed with
// the same signature sig, so the result always fails the same way. It
// returns the smallest tape found and how many shrinks were accepted.
// Attempts are capped; the cap is a budget of run calls, not shrinks.
func shrinkTape(run func(tape []uint64) (failed bool, signature string, output string), tape []uint64, sig string) ([]uint64, int) {
	attempts := 0
	accepted := 0
	try := func(cand []uint64) bool {
		if attempts >= maxShrinkAttempts {
			return false
		}
		attempts++
		failed, s, _ := run(cand)
		return failed && s == sig
	}
	drop := func(from, n int) []uint64 {
		out := make([]uint64, 0, len(tape)-n)
		out = append(out, tape[:from]...)
		out = append(out, tape[from+n:]...)
		return out
	}
	for chunk := len(tape) / 2; chunk >= 1; chunk /= 2 {
		for start := 0; start < len(tape); {
			end := min(start+chunk, len(tape))
			cand := drop(start, end-start)
			if try(cand) {
				tape = cand
				accepted++
			} else {
				start = end
			}
		}
		if attempts >= maxShrinkAttempts {
			return tape, accepted
		}
	}
	for i := range tape {
		if attempts >= maxShrinkAttempts {
			break
		}
		if tape[i] == 0 {
			continue
		}
		cand := cloneTape(tape)
		cand[i] = 0
		if try(cand) {
			tape[i] = 0
			accepted++
			continue
		}
		// 0 passed and tape[i] fails: halve toward the smallest failing
		// value between them.
		lo, hi := uint64(0), tape[i]
		for hi-lo > 1 && attempts < maxShrinkAttempts {
			mid := lo + (hi-lo)/2
			cand := cloneTape(tape)
			cand[i] = mid
			if try(cand) {
				hi = mid
			} else {
				lo = mid
			}
		}
		if hi < tape[i] {
			tape[i] = hi
			accepted++
		}
	}
	return tape, accepted
}

func cloneTape(tape []uint64) []uint64 {
	out := make([]uint64, len(tape))
	copy(out, tape)
	return out
}

// tapeHex writes each draw as 8 little-endian bytes in hex, the argument
// form a check attempt takes.
func tapeHex(tape []uint64) string {
	var b strings.Builder
	var tmp [8]byte
	for _, d := range tape {
		binary.LittleEndian.PutUint64(tmp[:], d)
		b.WriteString(hex.EncodeToString(tmp[:]))
	}
	return b.String()
}

func unhexTape(s string) []uint64 {
	if len(s)%16 != 0 {
		return nil
	}
	out := make([]uint64, 0, len(s)/16)
	for i := 0; i < len(s); i += 16 {
		raw, err := hex.DecodeString(s[i : i+16])
		if err != nil {
			return nil
		}
		out = append(out, binary.LittleEndian.Uint64(raw))
	}
	return out
}

// doneLine is one "ALLOYCHECK1 done" report from a check run.
type doneLine struct {
	draws []uint64
	fail  bool
	msg   string
}

func parseDone(output string) (doneLine, bool) {
	for _, line := range strings.Split(output, "\n") {
		rest, ok := strings.CutPrefix(line, "ALLOYCHECK1 done ")
		if !ok {
			continue
		}
		hexPart, rest, _ := strings.Cut(rest, " ")
		verdict, quoted, _ := strings.Cut(rest, " ")
		msg := quoted
		if u, err := strconv.Unquote(quoted); err == nil {
			msg = u
		}
		return doneLine{draws: unhexTape(hexPart), fail: verdict == "fail", msg: msg}, true
	}
	return doneLine{}, false
}

func hasBegin(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		if line == "ALLOYCHECK1 begin" {
			return true
		}
	}
	return false
}

// stripProtocol drops check protocol lines from output printed for a
// plain result.
func stripProtocol(output string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(output, "\n") {
		if strings.HasPrefix(line, "ALLOYCHECK1") {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}

// normalizeDigits replaces each run of digits with one "#", so a panic
// signature survives the numbers changing as a tape shrinks.
func normalizeDigits(s string) string {
	var b strings.Builder
	inDigits := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			if !inDigits {
				b.WriteByte('#')
			}
			inDigits = true
		} else {
			inDigits = false
			b.WriteRune(r)
		}
	}
	return b.String()
}

// attemptSignature names a failure the way shrink compares it: the
// failure message, or the first panic line with digits normalised.
func attemptSignature(output string, done doneLine, hasDone bool) string {
	if hasDone && done.fail {
		return done.msg
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "panic:") {
			return normalizeDigits(strings.TrimSpace(line))
		}
	}
	for _, line := range strings.Split(output, "\n") {
		if line != "" && !strings.HasPrefix(line, "ALLOYCHECK1") {
			return normalizeDigits(strings.TrimSpace(line))
		}
	}
	return ""
}

// attempt is one check run in attempt mode: a process of its own that is given
// the tape, and the seed for the order of its tasks.
type attempt struct {
	tape []uint64
	seed uint64

	failed    bool
	signature string
	output    string
	draws     []uint64
	hasDone   bool
	timedOut  bool
}

func (p *testPackage) attempt(r *testResult, tape []uint64, seed uint64) attempt {
	a := attempt{tape: tape, seed: seed}
	p.runOnce(r, &a)
	a.output, a.timedOut = r.out, r.timedOut
	var done doneLine
	done, a.hasDone = parseDone(a.output)
	if a.hasDone {
		a.draws = done.draws
		a.failed = done.fail
	} else {
		a.failed = r.failed && !a.timedOut
	}
	if a.failed {
		a.signature = attemptSignature(a.output, done, a.hasDone)
	}
	return a
}

// checkFailure is how a property check failed.
type checkFailure struct {
	inputs int
	shrunk int
	output string
	token  string
}

func (c *checkFailure) report(w io.Writer, name string) {
	fmt.Fprintf(w, "--- FAIL: %s (after %d inputs, shrunk %d times)\n%s", name, c.inputs, c.shrunk, c.output)
	if c.output != "" && !strings.HasSuffix(c.output, "\n") {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "    again: alloyc test -run %s -replay %s\n", name, c.token)
}

// replay runs the one attempt that a token holds.
func (p *testPackage) replay(r *testResult) {
	seed, tape, err := DecodeToken(p.t.Replay)
	if err != nil {
		r.failed, r.out = true, err.Error()+"\n"
		return
	}
	a := p.attempt(r, tape, seed)
	r.out, r.failed = stripProtocol(a.output), a.failed || a.timedOut
	if a.failed {
		r.check = &checkFailure{inputs: 1, output: r.out, token: p.t.Replay}
	}
}

// search goes on after the first run of a test, which has called t.Check: it
// tries many tapes, one attempt at a time, and shrinks one that fails.
func (p *testPackage) search(r *testResult) {
	first, failed := r.out, r.failed
	seed := seedForAttempts(p.t)
	// shrink shrinks a tape known to fail with sig and records the report for it.
	shrink := func(tape []uint64, sig string, inputs int) {
		shrunk, count := shrinkTape(func(tape []uint64) (bool, string, string) {
			a := p.attempt(r, tape, seed)
			return a.failed && !a.timedOut, a.signature, a.output
		}, cloneTape(tape), sig)
		final := p.attempt(r, shrunk, seed)
		r.check = &checkFailure{inputs: inputs, shrunk: count, output: stripProtocol(final.output), token: EncodeToken(seed, shrunk)}
	}
	done, hasDone := parseDone(first)
	switch {
	case hasDone && !done.fail:
		if failed {
			return // outside the check
		}
		inputs := p.t.Inputs
		if inputs < 1 {
			inputs = 100
		}
		for i := range inputs {
			tape := searchTape(seed, i)
			a := p.attempt(r, tape, seed)
			if a.timedOut {
				return // as r says
			}
			if a.failed {
				if a.hasDone {
					tape = a.draws
				}
				shrink(tape, a.signature, i+1)
				return
			}
		}
	default: // it failed, or it panicked and never was done
		if a := p.attempt(r, done.draws, seed); a.failed && !a.timedOut {
			shrink(done.draws, a.signature, 1)
			return
		}
		failed = true
		if hasDone {
			r.note = fmt.Sprintf("    note: did not reproduce under ALLOY_SCHED_SEED=%d\n", seed)
		}
	}
	r.out, r.failed, r.timedOut = first, failed, false
}

// envWithSeed is the process environment with ALLOY_SCHED_SEED set to
// seed, replacing any value already there.
func envWithSeed(seed uint64) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "ALLOY_SCHED_SEED=") {
			continue
		}
		env = append(env, e)
	}
	return append(env, "ALLOY_SCHED_SEED="+strconv.FormatUint(seed, 10))
}

// seedForAttempts is the seed attempts run under: the option, overridden
// by a valid ALLOY_SCHED_SEED already in the environment.
func seedForAttempts(t TestOptions) uint64 {
	if v, ok := os.LookupEnv("ALLOY_SCHED_SEED"); ok {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			return n
		}
	}
	return t.Seed
}
