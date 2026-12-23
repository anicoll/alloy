#!/usr/bin/env bash
# Open an issue for a failed scheduled run, or comment on the open one with
# the same title, so repeated failures stay in one place.
#
# env: REPO RUN_URL DIFF DIFF_KIND DIFF_FAMILIES STRESS STRESS_KIND CHALLENGE
# CHALLENGE_KIND, and GH_TOKEN for gh. The kinds are those of classify-failure.sh. A run that is wrong only in
# slot reuse, which is off by default, has a title of its own. DIFF_FAMILIES
# names the flag-profile families that diverged.
set -euo pipefail
kind=infrastructure
if [ "${DIFF_KIND:-}" = correctness ] || [ "${STRESS_KIND:-}" = correctness ] || [ "${CHALLENGE_KIND:-}" = correctness ]; then
  kind=correctness
elif [ "${DIFF_KIND:-}" = slots ]; then
  kind='slot reuse (switched off by default)'
fi
title="Scheduled difftest: $kind failure"
families=
for f in ${DIFF_FAMILIES:-}; do
  case $f in
  slots | combinedslots) families+=" $f (slot reuse, switched off by default, verification only);" ;;
  *) families+=" $f (enabled strategies);" ;;
  esac
done
body=$(printf 'Run: %s\n\n- difftest: %s (%s)\n- diverging flag profiles:%s\n- stress: %s (%s)\n- challenge corpus: %s (%s)\n\nThe logs, JSON rows and minimised fixtures (program, seed, expected and actual output, reproduction command) are attached to the run.\n' \
  "$RUN_URL" "$DIFF" "${DIFF_KIND:-n/a}" "${families:- none}" "$STRESS" "${STRESS_KIND:-n/a}" "${CHALLENGE:-n/a}" "${CHALLENGE_KIND:-n/a}")
existing=$(gh api "repos/$REPO/issues?state=open&creator=github-actions%5Bbot%5D&per_page=100" \
  --jq ".[] | select(.pull_request == null and .title == \"$title\") | .number" | head -n1)
if [ -n "$existing" ]; then
  gh api "repos/$REPO/issues/$existing/comments" -f body="$body" >/dev/null
  echo "commented on #$existing"
else
  gh api "repos/$REPO/issues" -f title="$title" -f body="$body" >/dev/null
  echo "opened: $title"
fi
