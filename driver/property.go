package driver

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// Replay tokens carry one property-check failure: the test it is of, the
// scheduler seed it needs and the tape of draws that produced it. The token is
// the prefix at1_ plus base64 URL encoding (no padding) of a version byte, the
// length of the test's name as a varint and the name, the seed as a varint, the
// draw count as a varint, each draw as a varint, and the CRC-32 of all that
// (little-endian).
const (
	replayPrefix  = "at1_"
	replayVersion = 2
)

// EncodeToken packs the test's name, seed and tape into one replay token.
func EncodeToken(test string, seed uint64, tape []uint64) string {
	var buf []byte
	buf = append(buf, replayVersion)
	var tmp [binary.MaxVarintLen64]byte
	put := func(v uint64) {
		n := binary.PutUvarint(tmp[:], v)
		buf = append(buf, tmp[:n]...)
	}
	put(uint64(len(test)))
	buf = append(buf, test...)
	put(seed)
	put(uint64(len(tape)))
	for _, d := range tape {
		put(d)
	}
	buf = binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
	return replayPrefix + base64.RawURLEncoding.EncodeToString(buf)
}

// DecodeToken unpacks a replay token. Errors name what is wrong: a bad
// prefix, an unsupported version, a wrong checksum, or a payload cut short.
func DecodeToken(s string) (test string, seed uint64, tape []uint64, err error) {
	if !strings.HasPrefix(s, replayPrefix) {
		return "", 0, nil, fmt.Errorf("replay token %q: want the %s prefix", s, replayPrefix)
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(s, replayPrefix))
	if err != nil {
		return "", 0, nil, fmt.Errorf("replay token: bad encoding: %v", err)
	}
	if len(raw) == 0 {
		return "", 0, nil, errors.New("replay token: truncated payload")
	}
	if raw[0] != replayVersion {
		return "", 0, nil, fmt.Errorf("replay token: unsupported version %d", raw[0])
	}
	truncated := errors.New("replay token: truncated payload")
	if len(raw) < 5 {
		return "", 0, nil, truncated
	}
	body, sum := raw[:len(raw)-4], binary.LittleEndian.Uint32(raw[len(raw)-4:])
	if crc32.ChecksumIEEE(body) != sum {
		return "", 0, nil, errors.New("replay token: wrong checksum: it is mistyped or cut short")
	}
	rest := body[1:]
	read := func() (uint64, bool) {
		v, n := binary.Uvarint(rest)
		if n <= 0 {
			return 0, false
		}
		rest = rest[n:]
		return v, true
	}
	n, ok := read()
	if !ok || n > uint64(len(rest)) {
		return "", 0, nil, truncated
	}
	test, rest = string(rest[:n]), rest[n:]
	seed, ok = read()
	if !ok {
		return "", 0, nil, truncated
	}
	count, ok := read()
	if !ok {
		return "", 0, nil, truncated
	}
	// Every draw takes at least one byte, so a count past the bytes left
	// is a cut-short payload, not a huge allocation.
	if count > uint64(len(rest)) {
		return "", 0, nil, truncated
	}
	tape = make([]uint64, 0, count)
	for i := uint64(0); i < count; i++ {
		v, ok := read()
		if !ok {
			return "", 0, nil, truncated
		}
		tape = append(tape, v)
	}
	if len(rest) > 0 {
		return "", 0, nil, errors.New("replay token: trailing data")
	}
	return test, seed, tape, nil
}

// inputState is where the random draws of search input i start under seed. It is
// a hash of both, so that no two inputs are stretches of one sequence, and the
// same seed tries the same inputs on any machine.
func inputState(seed uint64, i int) uint64 {
	mix := func(z uint64) uint64 {
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E9B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		return z ^ (z >> 31)
	}
	return mix(mix(seed+0x9E3779B97F4A7C15) + uint64(i))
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

// checkRun is what a test program has told of the property check of one run.
type checkRun struct {
	began, done, fail bool
	msg               string // of g.Fail
	draws             []uint64
	failedIn          bool   // something in the check has failed it, t.Error too
	place, said       string // of what first did
}

// stripValues takes the values out of a message: numbers, bools, quoted text and
// what is in brackets or braces.
func stripValues(s string) string {
	var b strings.Builder
	word := func(c byte) bool { return c == '_' || c|0x20 >= 'a' && c|0x20 <= 'z' || c >= '0' && c <= '9' }
	// past returns what follows the quote or bracket that s[i] opens, or 0.
	past := func(i int, shut byte) int {
		depth := 0
		for j := i + 1; j < len(s); j++ {
			switch {
			case shut == '"' && s[j] == '\\':
				j++
			case s[j] == shut && depth == 0:
				return j + 1
			case shut != '"' && s[j] == s[i]:
				depth++
			case shut != '"' && s[j] == shut:
				depth--
			}
		}
		return 0
	}
	shuts := map[byte]byte{'"': '"', '[': ']', '{': '}'}
	for i := 0; i < len(s); {
		c := s[i]
		if shut, ok := shuts[c]; ok {
			if j := past(i, shut); j > 0 {
				b.WriteByte(c)
				b.WriteByte(shut)
				i = j
				continue
			}
		}
		switch {
		case c >= '0' && c <= '9', c == '-' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			for i++; i < len(s) && (word(s[i]) || s[i] == '.' || (s[i] == '+' || s[i] == '-') && s[i-1] == 'e'); i++ {
			}
			b.WriteByte('#')
		case word(c):
			j := i
			for j < len(s) && word(s[j]) {
				j++
			}
			// A word of hexadecimal digits with a digit in it is a number too.
			w := s[i:j]
			hex := strings.Trim(w, "0123456789abcdefABCDEF") == "" && strings.ContainsAny(w, "0123456789")
			if w == "true" || w == "false" || hex {
				b.WriteByte('#')
			} else {
				b.WriteString(w)
			}
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// attemptSignature names a failure the way shrink compares it: where it was and
// the message without its values, the panic and where that was, and what alloyc
// says of a test that ended otherwise.
func attemptSignature(output, why string, run checkRun) string {
	sig := run.place + "\x00" + stripValues(run.said) + "\x00" + stripValues(why)
	// After a check that returned, a "panic:" is something the test printed.
	if i := strings.LastIndex(output, "panic: "); i >= 0 && !run.done {
		msg, rest, _ := strings.Cut(output[i:], "\n")
		at, _, _ := strings.Cut(rest, "\n")
		if !strings.HasPrefix(at, "    at ") {
			at = ""
		}
		sig += "\x00" + stripValues(msg) + "\x00" + at
	}
	return sig
}

// attempt is one check run in attempt mode: the test is given the draws, as
// "+" and a tape or "*" and the state random ones start from, and the seed for
// the order of its tasks.
type attempt struct {
	input string
	seed  uint64
	order int // the seed, where the worker is to be told it with the run
	limit time.Duration

	failed    bool
	signature string
	output    string
	draws     []uint64
	hasDone   bool
	timedOut  bool
}

func (p *testPackage) attempt(r *testResult, input string, seed uint64, limit time.Duration) attempt {
	a := attempt{input: input, seed: seed, limit: limit}
	// With -orders the seeds are small, and one worker takes all of them.
	if seed >= 1 && seed <= uint64(p.t.Orders) {
		a.order = int(seed)
	}
	r.attempt = &a
	p.runOnce(r)
	r.attempt = nil
	a.output, a.timedOut = r.out, r.stopped
	done := r.seen
	a.draws = done.draws
	a.failed = r.failed && !a.timedOut // by t too
	if a.failed {
		for _, why := range []string{done.msg, r.why} {
			if why != "" {
				a.output += "    " + why + "\n"
			}
		}
		a.signature = attemptSignature(r.out, r.why, done)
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

func (c *checkFailure) report(w io.Writer, name, again string) {
	fmt.Fprintf(w, "--- FAIL: %s (after %d inputs, shrunk %d times)\n%s", name, c.inputs, c.shrunk, c.output)
	if c.output != "" && !strings.HasSuffix(c.output, "\n") {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "    again: %s\n", again)
}

// replay runs the one attempt that a token holds.
func (p *testPackage) replay(r *testResult) {
	_, seed, tape, err := DecodeToken(r.replay)
	if err != nil {
		r.failed, r.out = true, err.Error()+"\n"
		return
	}
	a := p.attempt(r, "+"+tapeHex(tape), seed, p.t.Timeout)
	r.out, r.failed = a.output, a.failed || a.timedOut
	switch {
	case a.failed:
		r.check = &checkFailure{inputs: 1, output: r.out, token: r.replay}
	case !r.failed && !r.skip && !r.seen.began:
		r.failed, r.why = true, "the replay token is for a property check, and the test came to none"
	}
}

// token is the replay token of a run that has drawn draws. Zeros at the end go
// without saying.
func token(r *testResult, seed uint64, draws []uint64) string {
	for len(draws) > 0 && draws[len(draws)-1] == 0 {
		draws = draws[:len(draws)-1]
	}
	return EncodeToken(r.name, seed, draws)
}

// hung records a check that was stopped in the middle of an input. It isn't
// shrunk: each try that hangs takes the whole time limit.
func hung(r *testResult, seed uint64, inputs int) {
	out := r.out
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	r.check = &checkFailure{inputs: inputs, output: out + "    " + r.why + "\n", token: token(r, seed, r.seen.draws)}
}

// search goes on after the first run of a test, which has called t.Check: it
// tries many tapes, one attempt at a time, and shrinks one that fails.
func (p *testPackage) search(r *testResult) {
	first, failed, skip, why, choice := r.out, r.failed, r.skip, r.why, r.choice
	done := r.seen
	seed := seedForAttempts(p.t)
	// With -orders, the runs are spread over the orders 1 to n, and the first
	// run was in order 1.
	orders := p.t.Orders
	if orders > 0 {
		seed = 1
	}
	seedOf := func(i int) uint64 {
		if orders > 0 {
			return uint64(1 + i%orders)
		}
		return seed
	}
	// shrink shrinks a failed attempt and records the report for it. All of that
	// takes no longer than one test may.
	shrink := func(best attempt, inputs int) {
		deadline := time.Now().Add(p.t.Timeout)
		_, count := shrinkTape(func(tape []uint64) (bool, string, string) {
			left := time.Until(deadline)
			if left <= 0 {
				return false, "", ""
			}
			a := p.attempt(r, "+"+tapeHex(tape), best.seed, min(left, p.t.Timeout))
			deadline = deadline.Add(r.waited)
			if a.failed && a.signature == best.signature {
				best = a
			}
			return a.failed, a.signature, a.output
		}, cloneTape(best.draws), best.signature)
		r.check = &checkFailure{inputs: inputs, shrunk: count, output: best.output, token: token(r, best.seed, best.draws)}
		r.failed, r.skip, r.stopped = true, false, false
	}
	// try runs input number i and reports whether that ends the search.
	try := func(input string, i int, seed uint64) bool {
		a := p.attempt(r, input, seed, p.t.Timeout)
		switch {
		case a.timedOut:
			hung(r, seed, i)
		case a.failed:
			shrink(a, i)
		default:
			return false
		}
		return true
	}
	switch {
	// A t.Error in the check fails it too, though the check itself says nothing.
	case done.done && !done.fail && !done.failedIn, skip:
		if failed {
			return // outside the check
		}
		inputs := p.t.Inputs
		if inputs < 1 {
			inputs = 100
		}
		// The first input, all zeros, in the other orders.
		for k := 2; choice && k <= orders; k++ {
			if try("+", 1, uint64(k)) {
				return
			}
		}
		left := !done.done // t.Skip has left out all inputs so far
		for i := range max(inputs, orders) {
			s := seedOf(i)
			if try("*"+tapeHex([]uint64{inputState(s, i)}), i+1, s) {
				return
			}
			left = left && r.skip
		}
		skip = left || done.done && skip
	default: // it failed, or it panicked and never was done
		if a := p.attempt(r, "+"+tapeHex(done.draws), seed, p.t.Timeout); a.failed {
			shrink(a, 1)
			return
		}
		failed = true
		if done.done {
			if done.msg != "" {
				first += "    " + done.msg + "\n"
			}
			why = fmt.Sprintf("note: did not reproduce under ALLOY_SCHED_SEED=%d", seed)
		}
	}
	r.out, r.failed, r.why, r.skip, r.choice, r.stopped = first, failed, why, skip, choice, false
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
