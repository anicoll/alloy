# cand-concurrent-172



- generation seed: 172 (profile concurrent)
- toolchain: go1.27.5
- pinned revision: 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc

## Reproduce

ALLOY_DIFFTEST_MIN=concurrent:172 go test ./internal/audit/difftest -run MinimiseSeed -v

## Poison plan (release points replaced by destructive overwrite)

main.go:25:3 poison b after stmt@line 25

## Expected behaviour (stock Go)

1

## Actual behaviour

238

## Analysis output (golife analyse, abridged)

site main.go:12:24 decision=unknown verification=model_unsupported
site main.go:31:17 decision=unknown verification=model_unsupported
site main.go:24:11 decision=candidate verification=model_unsupported release=main.go:25:3(write_through)

