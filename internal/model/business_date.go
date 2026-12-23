package model

import "time"

// BusinessDate 返回 now 在本机本地时区（time.Local）的日历日，格式 YYYY-MM-DD。
// 日期类业务统一用它取「今天」；时间戳仍按 UTC 存储与传输。
func BusinessDate(now time.Time) string {
	return now.In(time.Local).Format("2006-01-02")
}
