#!/usr/bin/env bash
# Print the first seed of a scheduled difftest run, or fail when the run may
# not start: the seed count does not fit the job's time, or no seeds are left.
#
# usage: scheduled-seeds.sh RUN_NUMBER SEEDS_PER_FAMILY
#
# Each run owns 1,000 seeds, whatever it uses of them:
#   runs    1 to   999: 1,001,000 to 1,999,999
#   runs 1000 to  7999: 3,000,000 to 9,999,999
# 2,000,000 to 2,999,999 is left to one-off campaigns (#120 uses 2,000,000 to
# 2,001,499), and 10,000,000 up is reserved for the final validation (#129).
# Neither may be entered: a seed that ran here is no longer fresh there.
#
# The cap: one program costs up to 3.2 CPU-seconds, so 0.8 s of wall time on
# the runner's 4 CPUs. A run of N seeds has 11 N family programs, 360 loop
# comparisons (60 seeds, 2 kinds, 3 flag sets) and 120 metamorphic checks (30
# seeds, 4 programs):
#   N =  250: 0.8 x (2,750 + 480) = 2,584 s = 43 min
#   N = 1000: 0.8 x (11,000 + 480) = 9,184 s = 153 min
# The test's own limit is 110 minutes, so 250 leaves 2.6 times the estimate
# for a slower runner and for minimising divergences.
#
# The observability step does not depend on N. It has 482 retaining programs and
# 13 harmless slot ones, each run with and without the seed:
#   0.8 x 2 x (482 + 13) = 792 s = 13 min
# Its own limit is 37 minutes, 2.8 times the estimate. The two limits make
# 147 of the job's 160 minutes and leave 13 for the checkout, the toolchain and
# building golife. Raise the job's limit with either of them.
set -euo pipefail
max=250
run=$1 seeds=$2
[[ $seeds =~ ^[1-9][0-9]{0,5}$ ]] && ((seeds <= max)) ||
  { echo "seeds per family must be 1 to $max, not '$seeds'" >&2; exit 1; }
[[ $run =~ ^[1-9][0-9]{0,8}$ ]] || { echo "bad run number '$run'" >&2; exit 1; }
if ((run < 1000)); then
  first=$((1000000 + run * 1000))
else
  first=$((3000000 + (run - 1000) * 1000))
fi
((first + 1000 <= 10000000)) ||
  { echo "run $run has no seeds left below the reserved range at 10,000,000: choose a new layout" >&2; exit 1; }
echo "$first"
