package p2p

import (
	"testing"
	"time"
)

func TestSeedScheduleAllows(t *testing.T) {
	if !seedScheduleAllows(false, 23*60, 7*60, time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)) {
		t.Fatal("disabled schedule should always allow")
	}
	if !seedScheduleAllows(true, 9*60, 17*60, time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)) {
		t.Fatal("daytime schedule should allow 10:00")
	}
	if seedScheduleAllows(true, 9*60, 17*60, time.Date(2026, 12, 30, 18, 0, 0, 0, time.Local)) {
		t.Fatal("daytime schedule should reject 18:00")
	}
	if !seedScheduleAllows(true, 23*60, 7*60, time.Date(2026, 12, 30, 23, 30, 0, 0, time.Local)) {
		t.Fatal("overnight schedule should allow 23:30")
	}
	if !seedScheduleAllows(true, 23*60, 7*60, time.Date(2026, 12, 30, 6, 59, 0, 0, time.Local)) {
		t.Fatal("overnight schedule should allow 06:59")
	}
	if seedScheduleAllows(true, 23*60, 7*60, time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)) {
		t.Fatal("overnight schedule should reject 12:00")
	}
	if !seedScheduleAllows(true, 8*60, 8*60, time.Date(2026, 12, 30, 3, 0, 0, 0, time.Local)) {
		t.Fatal("equal start/end should allow all day")
	}
}

func TestUploadLimiterReserve(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newUploadLimiter()
	l.now = func() time.Time { return now }
	l.setLimitKBps(64)
	if wait := l.reserve(32 * 1024); wait != 0 {
		t.Fatalf("first chunk wait = %v, want 0 (unlimited burst of one reservation slot)", wait)
	}
	if wait := l.reserve(32 * 1024); wait != 500*time.Millisecond {
		t.Fatalf("second chunk wait = %v, want 500ms", wait)
	}
	// 时间推进后等待时间按剩余额度缩短。
	now = now.Add(300 * time.Millisecond)
	if wait := l.reserve(32 * 1024); wait != 700*time.Millisecond {
		t.Fatalf("third chunk wait = %v, want 700ms", wait)
	}
	l.setLimitKBps(0)
	if wait := l.reserve(1024 * 1024); wait != 0 {
		t.Fatalf("unlimited wait = %v, want 0", wait)
	}
	l.setLimitKBps(128)
	if wait := l.reserve(32 * 1024); wait != 0 {
		t.Fatalf("resetting limit should reset schedule, wait=%v", wait)
	}
}

func TestSetSeedControlAndScheduleState(t *testing.T) {
	svc := &Service{seeding: true, seedLimiter: newUploadLimiter()}
	svc.SetSeedControl(256, true, "22:30", "6:15")
	limit, enabled, start, end, sm, em := svc.seedControlState()
	if limit != 256 || !enabled || start != "22:30" || end != "6:15" || sm != 22*60+30 || em != 6*60+15 {
		t.Fatalf("state = %d %v %q %q %d %d", limit, enabled, start, end, sm, em)
	}
	if !svc.seedScheduleActive(time.Date(2026, 12, 30, 23, 0, 0, 0, time.Local)) {
		t.Fatal("23:00 should be inside 22:30-06:15 window")
	}
	if svc.seedScheduleActive(time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)) {
		t.Fatal("12:00 should be outside 22:30-06:15 window")
	}
	svc.SetSeeding(false)
	if svc.seedScheduleActive(time.Date(2026, 12, 30, 23, 0, 0, 0, time.Local)) {
		t.Fatal("seeding off should stop audio serving regardless of schedule")
	}
	// 非法时间回落到默认全天不限时段。
	svc.SetSeedControl(-1, true, "bad", "99:99")
	limit, _, start, end, sm, em = svc.seedControlState()
	if limit != 0 || start != defaultSeedScheduleStart || end != defaultSeedScheduleEnd || sm != 0 || em != 0 {
		t.Fatalf("fallback state = %d %q %q %d %d", limit, start, end, sm, em)
	}
	svc.SetSeeding(true)
	if !svc.seedScheduleActive(time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)) {
		t.Fatal("default 00:00-00:00 schedule should allow all day")
	}
}
