# cand-quiet-ambiguous-9025



- generation seed: 9025 (profile quiet-ambiguous)
- toolchain: go1.27.5
- pinned revision: 8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc

## Reproduce

ALLOY_DIFFTEST_MIN=quiet-ambiguous:9025 go test ./internal/audit/difftest -run MinimiseSeed -v

## Poison plan (release points replaced by destructive overwrite)

main.go:24:3 poison b after stmt@line 24

## Expected behaviour (stock Go)

EXIT:exit status 2 panic: 1 /  / goroutine 1 [running]:

## Actual behaviour

EXIT:exit status 2 panic: 238 /  / goroutine 1 [running]:

## Analysis output (golife analyse, abridged)

site main.go:11:24 decision=unknown verification=not_modelled
site main.go:23:11 decision=candidate verification=model_checked release=main.go:24:3(write_through)

