# VER-006: opt-in assumptions no layer can challenge

## io (`-trust-io-contract`)
```sh
(cd docs/audit/testdata/VER-006/io && go run .)                      # stock: bbbb cccc dddd
go run ./cmd/golife reuse -trust-io-contract -dir docs/audit/testdata/VER-006/io -out /tmp/io-out .
(cd docs/audit/testdata/VER-006/io && go build -overlay /tmp/io-out/overlay.json -o /tmp/io-rew . && /tmp/io-rew | cat -A)
```
Observed: `golife reuse: 1 transformed, 0 rejected`, site labelled `ASSUMES implementations of io.Reader.Read ... do not retain`.
The rewritten program prints `^@^@^@^@` three times (the retained buffers were reused and zeroed). Without the flag the site is
rejected: `plan is conditional on assumption io_no_retain, which is not accepted`.

## contract (`-contracts`)
`contracts.json` wrongly states that `bytes.NewBuffer` does not retain argument 0.
```sh
go run ./cmd/golife analyse -contracts=docs/audit/testdata/VER-006/contract/contracts.json -dir docs/audit/testdata/VER-006/contract .
go run ./cmd/golife verify -differential -dir docs/audit/testdata/VER-006/contract .
```
Observed: `decision candidate, unique transfer`, `release after bytes.NewBuffer(t3) (load_scalar) ... main.go:10:24`; the JSON
path carries `bytes.NewBuffer arg0 [trusted_contract]`. `verify -differential`: `~ no violations observed within instrumented
coverage; 1 unsupported construct(s) unverified` (exit 0). Poisoning the released store at the proposed point
(`main_poisoned.go.txt`, copy it over `main.go`) turns the clean exit into `panic: 238`.
