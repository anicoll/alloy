# Post-audit research phase — orchestration

Coordination record for the research phase that follows the #92 audit
closeout. This directory is the hub; the work itself lives in the
linked issues and in isolated worktrees. No implementation in Stages
2–4 may start from this document alone: Stage 2 is gated on Agent B
publishing and Agent A freezing the items listed below.

## Objective

Determine whether Alloy's ownership inference and automatic
memory-management research is sufficiently correct, general and useful
to justify continued investment. The audit decision is **Proceed with
restrictions** (`docs/audit/decision.md`). This phase either earns a
stronger decision or a documented Reconsider/Refactor decision. A
failed gate is a legitimate outcome.

## Baseline pin

| Item | Value |
|---|---|
| Research-phase baseline (this record) | `f607c427a630d11f4e428c153ce13b1da89bdce5` (closeout PR #127) |
| Final audited revision (`decision.md` §10) | `9d1bf2e` (closeout PR #123) |
| Original pinned audit revision | `8025452` |
| Toolchain | go1.27.5, linux/amd64 |
| Baseline recorded | 2026-12-21T08:27:17Z |

All evidence in this phase is recorded against an exact commit hash.
Evidence from `main` before the pin does not count for Stage 5.

## Workstreams

| Agent | Issue | Owns | Stage 1 deliverable (open until landed) |
|---|---|---|---|
| A | [#119](https://github.com/anicoll/alloy/issues/119) | Experimental methodology, independent workload selection, frozen manifests, final performance measurements | Frozen holdout v2 manifest, committed by hash **before** any further reuse/typed rule change; A/A and statistical protocol pre-registered |
| B | [#118](https://github.com/anicoll/alloy/issues/118) | Canonical allocation identity, shared analysis context, architectural consolidation, legacy retirement | Architectural baseline + proposed shared interfaces (see `interface-proposal.md` — draft for B to accept or reject) |
| C | [#117](https://github.com/anicoll/alloy/issues/117) | Independent release-point verification, actual plan evaluation, cross-function validation, model coverage | (Stage 2) Integrate verification with the agreed identity representation |
| D | [#120](https://github.com/anicoll/alloy/issues/120) | Adversarial differential testing, mutation resistance, fresh generated programs, independent counterexample discovery | Independent adversarial baseline, recorded before new generators or fixes |
| E | [#121](https://github.com/anicoll/alloy/issues/121) | Remaining correctness remediation, retention, build failures, unsupported behaviour, reporting | Reproductions of outstanding defects, **without** optimisation changes |
| F | [#128](https://github.com/anicoll/alloy/issues/128) | Deterministic reclamation feasibility | Proposed allocation-weighted classification and measurement specification (analysis-only) |
| G | [#129](https://github.com/anicoll/alloy/issues/129) | Final independent validation | Independent validation protocol (final assessment only after Stage 4 pin) |

Lettering in the original orchestration brief differs from the
workstream letters used inside issues #117–#121 (e.g. #119 is
"workstream C" there, Agent A here). The issue number is the
authoritative key; agent letters above follow the orchestration brief.

## Execution sequence

1. **Preparation (current).** A freezes corpus/design; B records
   baseline and proposes interfaces; D records the adversarial
   baseline independently; E reproduces defects without optimisation
   changes; F establishes the classification/measurement specification;
   G prepares the validation protocol. C has no Stage 1 item.
2. **Foundations.** B introduces canonical allocation identity; C
   integrates verification with it; E addresses correctness-sensitive
   defects; D independently challenges the changes. *Gate: B's
   interfaces are published and accepted before C/D/E migrate
   consumers.*
3. **Implementation.** B completes shared-context migration; C
   completes independent release-point verification; D expands
   generated-program and mutation coverage; E completes remaining
   remediation; F implements analysis-only reclamation classification.
4. **Integration.** One common revision; interface disagreements
   resolved; complete audit regression suite re-run; supported
   capabilities and restrictions confirmed; evaluation revision pinned.
5. **Independent evaluation.** A runs the frozen protocol; C reports
   verification coverage; D runs the fresh adversarial corpus; F
   evaluates reclamation opportunity; G independently reproduces and
   consolidates. No tuning against the frozen holdout.
6. **Research decision.** Apply `decision.md` §6 unchanged; record
   each outcome separately (practical optimisation, independent
   verification, deterministic reclamation feasibility); recommend
   the next direction. Do not begin another research phase until the
   decision is documented.

## Continuation gates (pre-registered, `decision.md` §6)

- **Performance (Reconsider):** holdout v2 frozen before rule changes,
  ≥4 workloads, ≥20 paired order-randomised runs in each of 2
  sessions, A/A empty-overlay control, t interval on log ratios.
  Continue only if ≥2 of 4 show 95% upper bound < 0.90 on CPU/op
  (A/A-adjusted) or < 0.80 on peak RSS, and no p99 regression > 5%.
- **Correctness (Refactor):** fresh independent pass, ≥1,500 fresh
  seeds per profile over the restricted subset, 0 unsafe results.
  One new P0 freezes the affected flag until fixed and independently
  verified; two P0s in three months, or one non-local P0, triggers
  Refactor.
- **Verification (Refactor):** within three months B1, B3, B4 are
  each closed or explicitly dropped with the dependent capability
  disabled. If B3/B4 cannot be built, release-point capabilities are
  out of scope.

Thresholds are not adjusted after observing results.

## Coordination rules

- Isolated worktrees or branches per agent; no unrelated changes.
- Agree shared interfaces before concurrent consumer migrations.
- Keep the frozen final holdout independent of implementation tuning.
- Preserve independent review of correctness-sensitive changes; a
  reviewer other than the implementation agent for each material fix.
- Preserve minimal counterexamples as permanent regression fixtures.
- Record evidence against exact commit hashes; link PRs and results
  to their issues.
- Escalate confirmed P0 findings immediately and freeze the affected
  capability.
- Do not weaken verification requirements to improve coverage, and do
  not reinterpret incomplete verification as success.
- **Prohibited in this phase:** physical reclamation, a custom
  allocator, LLVM integration, a compiler fork, removal of the Go GC,
  consumption of unverified `candidate` release points.

## Status at this record

Stage 1 baseline measurement: done — see
[`stage-1-baseline.md`](stage-1-baseline.md). Everything else in
Stage 1 is **open**, owned as in the table above. No Stage 2 work
is authorised by this commit.
