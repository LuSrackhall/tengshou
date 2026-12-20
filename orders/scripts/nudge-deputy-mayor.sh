#!/usr/bin/env bash
# Nudge the deputy-mayor session for one patrol tick.
# Pure plumbing: no issue selection, no workflow launch, no merge decision.
set -euo pipefail

target="${DEPUTY_MAYOR_ALIAS:-deputy-mayor}"

if ! gc session list --json | jq -e --arg t "$target" '.[] | select((.alias // .id // .name) == $t and .state == "active")' >/dev/null 2>&1; then
  echo "deputy-mayor session not active: $target"
  exit 0
fi

if gc session nudge "$target" "Run 'gc prime' and begin one issue-autopilot patrol tick." >/dev/null 2>&1; then
  echo "nudged $target"
else
  echo "nudge failed for $target" >&2
  exit 1
fi
