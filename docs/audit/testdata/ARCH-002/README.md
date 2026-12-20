# ARCH-002: model bounds reported but not enforced

    grep -n "MaxChannelDepth\|MaxAlloc" internal/model/*.go | grep -v _test

Observed at 8025452: the only non-definition uses are defaults (model.go:197-204) and
`bounds()` (machine.go:254,256), which copies them into the report. No code compares a
channel capacity or allocation count to them. `MaxGoroutines` is enforced (machine_ops.go:152).
`m.steps` is incremented in step() (machine.go:366) and never restored on backtrack, so
MaxSteps (2000) is a cumulative budget across all explored schedules, while model.go:189 says "per schedule".
