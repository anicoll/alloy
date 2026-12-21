# Audit record for issue #92

An independent review of Alloy's correctness, soundness, architecture, verification methodology and experimental evidence, followed by reproduction, remediation and independent verification of the fixes. This directory is the permanent record.

## Reviewed revision and environment

| Item | Value |
|---|---|
| Pinned revision | `8025452171bfa6b3796b8d2863ad3d8c2b9d7dfc` (origin/main, 2026-12-20) |
| Toolchain | go1.27.5 linux/amd64, `GOMAXPROCS=2` for timed runs |
| Machine | Intel i5-8600, 6 cores, no SMT, governor `powersave`, Linux 7.3.6 |
| Fix phase base | main at `8025452`; final state is `main` at `3110ac5`, after fix PRs #106 to #111 |
| Closeout | reviews at `1f7260d` (#113 to #116); fixes #122 to #126; final revision in [decision.md §10](decision.md) |

Environment detail, build configuration and the capability inventory are in [baseline.md](baseline.md).

## Process

1. **Findings with no implementation change.** Independent reviewers in separate git worktrees worked without sight of other reviewers' conclusions. Every reviewer was a separate agent, and each tried to disprove correctness. Evidence classes follow the issue (Implemented, Tested, Observed, Bounded verified, Conditionally established, Statically established, Formally proven, Unsupported, Unknown).
2. **Independent reproduction.** Every confirmed P0 and P1 was reproduced by agents that did not author it (#104 correctness, #103 concurrency). Nothing was refuted. Severities were revised (CC-004 to P0, CC-007, TR-002 and RT-001 to P2), duplicates merged (CC-003 into OWN-001), and one new finding was added (REPRO-001).
3. **Fixes.** One fixer per root-cause cluster, TDD, fixtures that fail at the base revision.
4. **Independent verification of each fix.** A different agent reran the original reproducers, wrote bypass attacks and checked over-restriction. A PR merged only on a VALID verdict, green CI and no conflicts. See [remediation.md](remediation.md).
5. **Consolidation.** [findings.md](findings.md), [remediation.md](remediation.md), [decision.md](decision.md).
6. **Closeout.** The same process again, run against the audit's own partially met criteria: the open P1, the reporting labels, CI reliability and the open counterexamples. See [closeout/README.md](closeout/README.md). Follow-up work is in issues #117 to #121.

## Reports, in reading order

| Report | Issue sections | PR |
|---|---|---|
| [baseline.md](baseline.md): pinned revision, environment, tests, capability inventory | §1 | #99 |
| [ownership.md](ownership.md): ownership and lifetime soundness | §2 | #97 |
| [control-flow.md](control-flow.md): control flow and SSA | §3 | #97 |
| [concurrency.md](concurrency.md): synchronization and native vector clocks | §4 | #96 |
| [storage.md](storage.md): storage evolution and replacement | §5 | #98 |
| [transformations.md](transformations.md): transformation equivalence | §6 | #98 |
| [runtime.md](runtime.md): Go runtime and GC compatibility | §7 | #98 |
| [verification.md](verification.md): verification architecture and TCB | §8 | #100 |
| [differential-testing.md](differential-testing.md): generated programs against a poison oracle | §9 | #100 |
| [mutation-testing.md](mutation-testing.md): mutation of the ownership engine | §10 | #100 |
| [architecture.md](architecture.md): packages, duplication, limits | §11 | #101 |
| [performance.md](performance.md): benchmark methodology and reproduction | §12 | #105 |
| [formal-model.md](formal-model.md): minimal abstract model and invariants | §13 | #102 |
| [reproduction-correctness.md](reproduction-correctness.md): independent reproduction | §14 | #104 |
| [reproduction-concurrency.md](reproduction-concurrency.md): independent reproduction | §14 | #103 |
| [findings.md](findings.md): consolidated register (every finding, final severity, status) | §14, §15 | consolidation PR |
| [remediation.md](remediation.md): fix PRs, verification rounds, cost, backlog | §15 | consolidation PR |
| [decision.md](decision.md): acceptance criteria and research decision | §17, §19 | consolidation PR |

Fix PRs: #110 sync-model, #107 slots, #111 slots-foreign-store, #108 release-point, #106 native-verifier, #109 reuse-rewrite. Verification reports and the attack programs: [remediation/verification/](remediation/verification/).

## How to reproduce

- Per-finding reproducers: `docs/audit/testdata/<ID>/` and `docs/audit/testdata/REPRO-<ID>/`. Each has a README or header comment with the exact command and the observed output at the pinned revision. Go tooling ignores `testdata`, so CI is unaffected.
- Differential campaign (1050 generated programs, poison oracle): `docs/audit/scripts/difftest.sh difftest-out`. Single program: `ALLOY_DIFFTEST_FILE=$PWD/docs/audit/testdata/DIFF-001/main.go go test ./internal/audit/difftest -run TestCheckFile -v`.
- Mutation study (34 mutants, throwaway worktree at the pinned revision): `docs/audit/scripts/mutation.sh mutation-out`. Catalogue: `scripts/mutants.py`; driver `scripts/mutate.py`.
- Formal differential: `go run ./docs/audit/testdata/formal -n 300000 -seed 7`.
- Performance: `docs/audit/testdata/perf/` (raw data and `scripts/{drv,an}.py`, `run1.sh`, `run2.sh`) and the repo's `bench/reproduce.sh`.
- Verification attacks: `docs/audit/remediation/verification/testdata/`.

Check out the pinned revision before rerunning the audit commands. Several reproducers (CC-005, CC-006) are sleep-ordered; the deterministic drivers are `REPRO-CC-005` and `REPRO-CC-006`.
