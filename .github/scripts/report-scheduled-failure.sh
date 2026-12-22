#!/usr/bin/env bash
# Open an issue for a failed scheduled run, or comment on the open one with
# the same title, so repeated failures stay in one place.
#
# env: REPO RUN_URL DIFF DIFF_KIND DIFF_FAMILIES STRESS STRESS_KIND, and GH_TOKEN
# for gh. DIFF_FAMILIES names the flag-profile families that diverged: slots and
# combinedslots test a strategy that is off by default.
set -euo pipefail
kind=infrastructure
if [ "${DIFF_KIND:-}" = correctness ] || [ "${STRESS_KIND:-}" = correctness ]; then
  kind=correctness
fi
title="Scheduled difftest: $kind failure"
families=
for f in ${DIFF_FAMILIES:-}; do
  case $f in
  slots | combinedslots) families+=" $f (slot reuse, switched off by default, verification only);" ;;
  *) families+=" $f (enabled strategies);" ;;
  esac
done
body=$(printf 'Run: %s\n\n- difftest: %s (%s)\n- diverging flag profiles:%s\n- stress: %s (%s)\n\nThe logs, JSON rows and minimised fixtures (program, seed, expected and actual output, reproduction command) are attached to the run.\n' \
  "$RUN_URL" "$DIFF" "${DIFF_KIND:-n/a}" "${families:- none}" "$STRESS" "${STRESS_KIND:-n/a}")
existing=$(gh api "repos/$REPO/issues?state=open&creator=github-actions%5Bbot%5D&per_page=100" \
  --jq ".[] | select(.pull_request == null and .title == \"$title\") | .number" | head -n1)
if [ -n "$existing" ]; then
  gh api "repos/$REPO/issues/$existing/comments" -f body="$body" >/dev/null
  echo "commented on #$existing"
else
  gh api "repos/$REPO/issues" -f title="$title" -f body="$body" >/dev/null
  echo "opened: $title"
fi
