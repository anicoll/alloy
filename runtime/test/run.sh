#!/usr/bin/env bash
# Runtime tests. usage: test/run.sh [bench|tsan]
# To test another architecture, CC names a script that runs a cross compiler and
# RUN what runs its programs: RUN="qemu-aarch64 -L /usr/aarch64-linux-gnu".
set -euo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
rt=$(dirname "$dir")
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
CC=${CC:-clang}
flags=(-std=gnu11 -O3 -flto -pthread -Wall -Wextra)
[[ $(uname) == Linux ]] && command -v ld.lld >/dev/null && flags+=(-fuse-ld=lld)
build() { "$CC" "${flags[@]}" "$dir/$1.c" "$rt"/*.[cS] -o "$out/$1"; }
RUN=${RUN:-}
command -v timeout >/dev/null || timeout() { shift; "$@"; }  # macOS has none

if [[ ${1:-} == bench ]]; then
  build bench
  $RUN "$out/bench"
  exit
fi
if [[ ${1:-} == tsan ]]; then  # gcc: ships the TSan runtime
  for t in basic tasks alloc stall; do
    gcc -std=gnu11 -O1 -g -fsanitize=thread -pthread "$dir/$t.c" "$rt"/*.c -o "$out/$t"
    echo "== tsan $t"
    setarch -R timeout 300 "$out/$t"
  done
  exit
fi

if echo '#include <openssl/ssl.h>' | "$CC" -E - >/dev/null 2>&1; then
  "$CC" -std=gnu11 -fsyntax-only "$dir/tls_abi.c"
  echo "== the OpenSSL declarations match"
fi

for t in basic tasks alloc fail float stall; do build "$t"; done
for n in 1 2 8; do
  for t in basic tasks alloc; do
    echo "== $t (ALLOY_THREADS=$n)"
    ALLOY_THREADS=$n timeout 120 $RUN "$out/$t"
  done
done

for n in 1 2; do
  echo "== stall (ALLOY_THREADS=$n)"
  ALLOY_THREADS=$n timeout 60 $RUN "$out/stall"
done

failed=0
# expect MODE CODE "stderr text" [env...]
expect() {
  local mode=$1 code=$2 want=$3 rc=0
  shift 3
  timeout 30 env "$@" $RUN "$out/fail" "$mode" >"$out/so" 2>"$out/se" || rc=$?
  if [[ $rc != "$code" || "$(cat "$out/se")" != "$want" || "$(cat "$out/so")" != before ]]; then
    echo "FAIL $mode: rc=$rc"
    cat "$out/so" "$out/se"
    failed=1
  fi
}
at=$'\n    at a.alloy:'
expect overflow 2 "panic: stack overflow"
expect overflow-task 2 "panic: stack overflow"
for m in deadlock deadlock-tasks deadlock-mutex deadlock-select; do
  expect $m 2 "panic: all tasks are asleep - deadlock!"
done
expect starved 2 "panic: out of memory: cannot allocate a task stack" ALLOY_MAX_STACKS=10
expect index 2 "panic: index out of range [5] with length 3${at}12"
expect slice 2 "panic: slice bounds out of range [5] with length 3${at}12"
expect div 2 "panic: integer divide by zero${at}12"
expect int-overflow 2 "panic: integer overflow: 9223372036854775807 + 1${at}12"
expect int-overflow-neg 2 "panic: integer overflow: -(-9223372036854775808)${at}12"
expect panic-task 2 "panic: in task${at}3"
expect send-closed 2 "panic: send on closed channel"
expect wait-twice 2 "panic: wait called twice on a task"
expect exit 7 ""
[[ $failed == 0 ]] && echo "== panics ok"

if command -v go >/dev/null; then
  echo "== floats against Go's strconv"
  mkdir "$out/go"
  cat >"$out/go/gen.go" <<'GOEOF'
// Writes requests to stdout and Go's answers to the file named by the argument.
package main

import (
	"bufio"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
)

func main() {
	in := bufio.NewWriter(os.Stdout)
	f, _ := os.Create(os.Args[1])
	want := bufio.NewWriter(f)
	defer func() { in.Flush(); want.Flush(); f.Close() }()
	r := rand.New(rand.NewSource(1))
	one := func(bits int, u uint64, verb byte, prec int) {
		var v float64
		if bits == 32 {
			v = float64(math.Float32frombits(uint32(u)))
		} else {
			v = math.Float64frombits(u)
		}
		s := strconv.FormatFloat(v, verb, prec, bits)
		fmt.Fprintf(in, "%d %x %c %d\n", bits, u, verb, prec)
		fmt.Fprintln(want, s)
	}
	parse := func(s string) {
		v, err := strconv.ParseFloat(s, 64)
		fmt.Fprintf(in, "p %s\n", s)
		if err != nil {
			fmt.Fprintln(want, "0 0000000000000000")
		} else {
			fmt.Fprintf(want, "1 %016x\n", math.Float64bits(v))
		}
	}
	verbs := []byte{'g', 'f', 'e'}
	specials := []float64{0, math.Copysign(0, -1), 1, -1, 0.1, 1e6, 100000, 1e20, 1e21, 1e-4, 1e-5, 2.5, 0.5, 1.5,
		math.Inf(1), math.Inf(-1), math.NaN(), math.MaxFloat64, math.SmallestNonzeroFloat64, math.MaxFloat32,
		math.SmallestNonzeroFloat32, 1 << 53, 1<<53 + 2, 123456789, 9.999999999999999e22, 1e22, 1e23}
	for i := -1074; i <= 1023; i++ {
		specials = append(specials, math.Ldexp(1, i))
	}
	for i := -323; i <= 308; i++ {
		v, _ := strconv.ParseFloat("1e"+strconv.Itoa(i), 64)
		specials = append(specials, v)
	}
	for _, v := range []float64{0.1, math.MaxFloat64, -math.MaxFloat64, math.SmallestNonzeroFloat64, 0x1.fffffffffffffp-1022, 0, 1e21} {
		for _, vb := range verbs {
			for _, p := range []int{100, 101, 120, 350, 400, 767, 800, 801, 1074, 1075, 5000} {
				one(64, math.Float64bits(v), vb, p)
			}
		}
	}
	for _, v := range specials {
		for _, vb := range verbs {
			for _, p := range []int{-1, 0, 1, 3, 17} {
				one(64, math.Float64bits(v), vb, p)
				one(32, uint64(math.Float32bits(float32(v))), vb, p)
			}
		}
	}
	for i := 0; i < 1000000; i++ {
		u := r.Uint64()
		switch i % 4 {
		case 1:
			u = math.Float64bits(float64(r.Intn(1000000)) / []float64{1, 10, 100, 1000}[r.Intn(4)])
		case 2:
			u = math.Float64bits(r.NormFloat64() * math.Pow(10, float64(r.Intn(40)-20)))
		}
		one(64, u, verbs[i%3], -1)
		one(32, uint64(r.Uint32()), verbs[(i/3)%3], -1)
		if i%5 == 0 {
			one(64, u, verbs[r.Intn(3)], r.Intn(20))
		}
		if i%200 == 0 {
			// More digits than a double has, at sizes on both sides of them.
			one(64, u, verbs[r.Intn(3)], []int{20, 100, 800, 1200}[r.Intn(4)]+r.Intn(400))
			one(64, uint64(r.Intn(1000)+1), verbs[r.Intn(3)], 700+r.Intn(500)) // subnormal: the most digits
		}
		if i%3 == 0 {
			v := math.Float64frombits(u)
			parse(strconv.FormatFloat(v, 'g', -1, 64))
			parse(strconv.FormatFloat(v, 'e', r.Intn(30), 64))
		}
		if i%20 == 0 {
			const al = "0123456789012345.eE+-xp infa"
			b := make([]byte, 1+r.Intn(8))
			for j := range b {
				b[j] = al[r.Intn(len(al))]
			}
			// Digit-separator underscores are deliberately not accepted, so none here.
			parse(string(b))
		}
	}
	for _, s := range []string{"inf", "-Inf", "+INFINITY", "nan", "NaN", "-nan", "1e400", "-1e400", "1e-400", "0x1p4", "0x1.8p-3", "0x10", ".5", "5.", ".", "1e", "", " 1", "1 ", "00012.50", "123456789012345678901234567890", "0.000000000000000000000000000001234"} {
		if s != "" {
			parse(s)
		}
	}
}

GOEOF
  (cd "$out/go" && GO111MODULE=off go run gen.go ../want >../in)
  $RUN "$out/float" <"$out/in" >"$out/got"
  cmp "$out/got" "$out/want" && echo "$(wc -l <"$out/want") cases identical" || failed=1
fi
exit $failed
