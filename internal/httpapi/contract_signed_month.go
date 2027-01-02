package httpapi

import (
	"strings"
	"time"
)

// normalizeSignedMonthParam 解析台账筛选查询参数 signed_month：仅接受 YYYY-MM
// （月份 01–12），空值或非法格式一律返回空串（按未设置处理，与 year 宽松容错一致）。
func normalizeSignedMonthParam(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) != len("2006-01") {
		return ""
	}
	parsed, err := time.Parse("2006-01", v)
	if err != nil || parsed.Format("2006-01") != v {
		return ""
	}
	return v
}
