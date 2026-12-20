#!/bin/sh
# Reproduces BASE-008: testdata/adversarial/channel_signal_class sometimes
# yields no use_after_free under `golife run -shadow=native`.
# Usage (from the repository root, at 8025452):  sh docs/audit/testdata/BASE-008/reproduce.sh
# Needs CPU contention to show up; the script starts 8 concurrent loops.
set -e
root=$(pwd)
tmp=$(mktemp -d)
go build -o "$tmp/golife" ./cmd/golife
cd testdata/adversarial/channel_signal_class
loop() {
  for i in $(seq 1 60); do
    GOMAXPROCS=8 "$tmp/golife" run -shadow=native -dir . . > "$tmp/o.$1.$i" 2>&1
    if grep -q use_after_free "$tmp/o.$1.$i"; then rm "$tmp/o.$1.$i"; fi
  done
}
for j in 1 2 3 4 5 6 7 8; do loop $j & done
wait
echo "runs without use_after_free (of 480): $(ls "$tmp" | grep -c '^o\.')"
echo "outputs kept in $tmp"
