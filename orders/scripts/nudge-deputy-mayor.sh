#!/usr/bin/env bash
# Deliver the deputy-mayor patrol notice to the mayor session.
# The mayor forwards one short prompt to deputy-mayor and ends its turn.
set -euo pipefail

target="${MAYOR_ALIAS:-mayor}"
message='【副市长巡检班】先 gc session wake deputy-mayor（若 asleep），再用 gc session nudge deputy-mayor 发送「开始本轮定时巡检：检查 PR 队列、在途 bead 和 worker 状态、CI 结果；按既有规则推进并回一份 ≤5 行简报给 mayor」。发完即结束本回合，不要自己执行巡检、不要等待。'

if ! gc session list --json | jq -e --arg t "$target" '(.sessions // []) | any(.[]; ((.alias // .id // .name) == $t) and .state == "active")' >/dev/null 2>&1; then
  echo "mayor session not active: $target"
  exit 0
fi

if gc session nudge "$target" --delivery wait-idle "$message" >/dev/null 2>&1; then
  echo "nudged $target"
else
  echo "nudge failed for $target" >&2
  exit 1
fi
