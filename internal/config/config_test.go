package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultLanguageFollowsSystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := st.Get().Language; got != "system" {
		t.Fatalf("default language = %q, want system", got)
	}
}

func TestNormalizeLanguageKeepsExplicitChoice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"language":"en"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := st.Get().Language; got != "en" {
		t.Fatalf("language = %q, want en", got)
	}
	if err := os.WriteFile(path, []byte(`{"language":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatalf("Open empty language: %v", err)
	}
	if got := st.Get().Language; got != "system" {
		t.Fatalf("empty language = %q, want system", got)
	}
}

func TestDefaultDiscoveryURLAutoEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := st.Get().DiscoveryURL; got != DefaultDiscoveryURL {
		t.Fatalf("default discovery_url = %q, want %q", got, DefaultDiscoveryURL)
	}
}

func TestLegacySettingsGetDefaultDiscoveryURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	// 旧版本写出的设置文件没有 discovery_url 字段，应自动补上默认发现服务器。
	if err := os.WriteFile(path, []byte(`{"quality":"high","language":"zh-CN"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := st.Get().DiscoveryURL; got != DefaultDiscoveryURL {
		t.Fatalf("legacy discovery_url = %q, want %q", got, DefaultDiscoveryURL)
	}
}

func TestExplicitEmptyDiscoveryURLDisables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"discovery_url":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := st.Get().DiscoveryURL; got != "" {
		t.Fatalf("explicit empty discovery_url = %q, want empty", got)
	}
	if _, err := st.Update(func(s *Settings) { s.Quality = QualityStandard }); err != nil {
		t.Fatalf("Update: %v", err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := st.Get().DiscoveryURL; got != "" {
		t.Fatalf("explicit empty discovery_url after save = %q, want empty", got)
	}
}

func TestSeedControlSettingsNormalizeAndSync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"seed_upload_limit_kb":-5,"seed_schedule_start":"7:5","seed_schedule_end":"25:00"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := st.Get()
	if got.SeedUploadLimitKB != 0 {
		t.Fatalf("negative upload limit = %d, want 0", got.SeedUploadLimitKB)
	}
	if got.SeedScheduleStart != "07:05" {
		t.Fatalf("start = %q, want 07:05", got.SeedScheduleStart)
	}
	if got.SeedScheduleEnd != "07:00" {
		t.Fatalf("invalid end = %q, want default 07:00", got.SeedScheduleEnd)
	}
	if _, err := st.Update(func(s *Settings) {
		s.SeedUploadLimitKB = 512
		s.SeedScheduleEnabled = true
		s.SeedScheduleStart = "22:30"
		s.SeedScheduleEnd = "06:15"
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	v := st.Get().SyncView()
	if v.SeedUploadLimitKB != 512 || !v.SeedScheduleEnabled || v.SeedScheduleStart != "22:30" || v.SeedScheduleEnd != "06:15" {
		t.Fatalf("SyncView seed fields = %+v", v)
	}
}
