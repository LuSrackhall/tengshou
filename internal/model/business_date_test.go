package model

import (
	"testing"
	"time"
)

func TestBusinessDateShanghaiEarlyMorning(t *testing.T) {
	orig := time.Local
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	time.Local = loc
	defer func() { time.Local = orig }()

	now := time.Date(2026, 12, 12, 0, 30, 0, 0, loc)
	if got := BusinessDate(now); got != "2026-12-12" {
		t.Fatalf("BusinessDate(%v) = %q, want 2026-12-12 (not 2026-12-11)", now, got)
	}
	if utc := now.UTC().Format("2006-01-02"); utc != "2026-12-11" {
		t.Fatalf("UTC date = %q, want 2026-12-11 (00:30 Shanghai is still the previous UTC day)", utc)
	}
}

func TestBusinessDateIgnoresInputLocation(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	// UTC 2026-12-11 16:30 即 Asia/Shanghai 本地 2026-12-12 00:30。
	now := time.Date(2026, 12, 11, 16, 30, 0, 0, time.UTC)
	if got := BusinessDate(now); got != "2026-12-12" {
		t.Fatalf("BusinessDate(%v) = %q, want 2026-12-12", now, got)
	}
}

func TestBusinessDateEquivalentToTimeNowLocalFormat(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() { time.Local = orig }()

	// EX-013：等价于 time.Now().In(time.Local).Format("2006-01-02")。
	now := time.Now()
	want := now.In(time.Local).Format("2006-01-02")
	if got := BusinessDate(now); got != want {
		t.Fatalf("BusinessDate(%v) = %q, want %q", now, got, want)
	}
}
