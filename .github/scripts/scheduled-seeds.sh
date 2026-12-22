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
# The cap: one program costs about 4.8 CPU-seconds, so 1.2 s of wall time on
# the runner's 4 CPUs. A run of N seeds has 10 N family programs, 360 loop
# comparisons (60 seeds, 2 kinds, 3 flag sets) and 120 metamorphic checks (30
# seeds, 4 programs):
#   N =  250: 1.2 x (2,500 + 480) = 3,576 s = 60 min
#   N = 1000: 1.2 x (10,000 + 480) = 12,576 s = 210 min
# The test's own limit is 110 minutes, so 250 leaves 1.8 times the estimate
# for a slower runner and for minimising divergences.
#
# The observability step does not depend on N. It has 412 retaining programs and
# 13 harmless slot ones, each run with and without the seed:
#   1.2 x 2 x (412 + 13) = 1,020 s = 17 min
# Its own limit is 30 minutes, again 1.8 times the estimate. The two limits make
# 140 of the job's 150 minutes and leave 10 for the checkout, the toolchain and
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
