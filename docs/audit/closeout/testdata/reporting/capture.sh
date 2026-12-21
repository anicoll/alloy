#!/bin/sh
# Regenerates the *.txt example outputs from the repository root. Paths are made relative.
set -e
G=${GOLIFE:-/tmp/golife}
[ -x "$G" ] || go build -o "$G" ./cmd/golife
T=docs/audit/closeout/testdata/reporting
R=$(pwd)
out() { f=$1; shift; { "$@" 2>&1 || true; } | grep -v 'ALLOY EVENT' | sed "s#$R/##g" > "$T/$f"; }
out analyse-demo.txt "$G" analyse ./cmd/demo
out analyse-checked.txt "$G" analyse ./$T/checked
out analyse-checked.json "$G" analyse -format=json ./$T/checked
out analyse-trusted.txt "$G" analyse -contracts=builtin ./$T/trusted
out reuse-trusted.txt "$G" reuse -trust-io-contract ./$T/trusted
out reuse-trusted.json "$G" reuse -trust-io-contract -format=json ./$T/trusted
out coverage-trusted.txt "$G" coverage -transform -pipeline ./$T/trusted
out reclaim-trusted.txt "$G" reclaim ./$T/trusted
out run-model-clean.txt "$G" run -shadow=model ./$T/clean
out run-native-clean.txt "$G" run -shadow=native ./$T/clean
out run-native-clean.json "$G" run -shadow=native -format=json ./$T/clean
out verify-clean.txt "$G" verify -differential ./$T/clean
out reclaim-demo.txt "$G" reclaim -all ./cmd/demo
out summaries-clean.txt "$G" summaries ./$T/clean
