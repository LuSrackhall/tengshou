#!/bin/sh
gc session wake deputy-mayor-assistant >/dev/null 2>&1 || true
exec gc session nudge deputy-mayor-assistant --delivery wait-idle '【副市长助理巡检班】开始本轮非主线平台巡检：检查 build-macos 的 main/tag workflow、E2E 结果、macOS 三件资产与待跟进事项；按既有规则推进并回一份 ≤5 行简报给 deputy-mayor。'
