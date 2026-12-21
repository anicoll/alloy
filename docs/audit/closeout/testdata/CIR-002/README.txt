Reproducers for CIR-002 to CIR-005 (golife built from origin/main 1f7260d).
Each directory is a one-file module. Run from the repo root with a golife binary:

  golife run -shadow=native -timeout=3s -dir docs/audit/closeout/testdata/CIR-002/sleep_forever .     # hangs, -timeout ignored
  golife run -shadow=native -timeout=3s -dir docs/audit/closeout/testdata/CIR-002/spin_after_use .    # hangs
  golife run -shadow=native -timeout=3s -dir docs/audit/closeout/testdata/CIR-002/deadlock .          # hangs (timer goroutine hides the runtime deadlock detector)
  golife verify -differential -timeout=3s -dir docs/audit/closeout/testdata/CIR-002/sleep_forever .   # hangs, -timeout ignored
  golife run -exec -timeout=3s -dir docs/audit/closeout/testdata/CIR-002/sleep_20s .                 # 21 s, exit 0 (CIR-004)
  # CIR-005: kill the instrumented child from another shell while verify runs
  golife verify -differential -format=json -dir docs/audit/closeout/testdata/CIR-002/sleep_forever .  # then: pkill -KILL -x instrumented ; exit 0, "ok": true
