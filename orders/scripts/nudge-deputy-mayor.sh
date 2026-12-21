#!/usr/bin/env bash
# Issue-autopilot gate: notify the mayor only when city state changed or a watchdog fires.
set -euo pipefail

target="${MAYOR_ALIAS:-mayor}"
deputy="${DEPUTY_ALIAS:-deputy-mayor}"
state_dir="${ISSUE_AUTOPILOT_STATE_DIR:-$HOME/.cache/gc-watch}"
state_file="$state_dir/issue-autopilot.state"
watchdog_seconds="${ISSUE_AUTOPILOT_WATCHDOG_SECONDS:-3600}"
message='【副市长推进班】先 gc session wake deputy-mayor（若 asleep），再用 gc session nudge deputy-mayor 发送「开始本轮推进：按市长同等能力全面检查项目（PR 队列、在途 bead 与 worker、CI、Issue、发版与改进机会），自主判定并推进最有价值的工作，回一份 ≤5 行简报给 mayor」。发完即结束本回合，不要自己执行推进、不要等待。'

sessions=$(gc session list --json 2>/dev/null || true)

if ! printf '%s' "$sessions" | jq -e --arg t "$target" '(.sessions // []) | any(.[]; ((.alias // .id // .name) == $t) and .state == "active")' >/dev/null 2>&1; then
  echo "mayor session not active: $target"
  exit 0
fi

if printf '%s' "$sessions" | jq -e --arg d "$deputy" '(.sessions // []) | any(.[]; ((.alias // .name // .id) == $d) and .state == "active")' >/dev/null 2>&1; then
  echo "deputy-mayor active: skip this tick"
  exit 0
fi

work=$(gc bd list --rig tengshou --json 2>/dev/null || echo '[]')
digest=$(printf '%s' "$work" | jq -c '[.[] | select((.issue_type // "") != "session") | {id, status, labels}] | sort_by(.id)' | shasum -a 256 | awk '{print $1}')
active=$(printf '%s' "$work" | jq -r '[.[] | select(.status == "in_progress")] | length')

last_digest=""
last_ts=0
if [ -f "$state_file" ]; then
  read -r last_digest last_ts < "$state_file" || true
fi

now=$(date +%s)
if [ "$digest" = "$last_digest" ]; then
  age=$(( now - ${last_ts:-0} ))
  if [ "$active" -gt 0 ] && [ "$age" -ge "$watchdog_seconds" ]; then
    message='【副市长推进班·看门狗】已 60 分钟无状态变化且仍有 in_progress 工作，请核查是否卡住：先 gc session wake deputy-mayor（若 asleep），再 gc session nudge deputy-mayor 发送「开始本轮推进：按市长同等能力全面检查项目（PR 队列、在途 bead 与 worker、CI、Issue、发版与改进机会），自主判定并推进最有价值的工作，回一份 ≤5 行简报给 mayor」。发完即结束本回合，不要自己执行推进、不要等待。'
    echo "watchdog fired: no state change for ${age}s with active work"
  else
    echo "skip: no state change (active=$active, age=${age}s)"
    exit 0
  fi
else
  echo "state changed: nudging"
fi

if gc session nudge "$target" --delivery wait-idle "$message" >/dev/null 2>&1; then
  mkdir -p "$state_dir"
  printf '%s %s\n' "$digest" "$now" > "$state_file"
  echo "nudged $target"
else
  echo "nudge failed for $target" >&2
  exit 1
fi
