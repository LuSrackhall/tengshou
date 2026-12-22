#!/bin/sh
exec gc session nudge mayor --delivery wait-idle '【副市长巡检班】先 gc session wake deputy-mayor（若 asleep），再用 gc session nudge deputy-mayor 发送「开始本轮定时巡检：检查 PR 队列、在途 bead 和 worker 状态、CI 结果；按既有规则推进并回一份 ≤5 行简报给 mayor」。发完即结束本回合，不要自己执行巡检、不要等待。'
