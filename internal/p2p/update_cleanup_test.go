package p2p

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupPublishDirKeepsCurrentAndNewestAndroid(t *testing.T) {
	dataDir := t.TempDir()
	pub := filepath.Join(dataDir, "updates", "publish")
	if err := os.MkdirAll(pub, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{
		"MusicNet-Desktop-v0.1.101-windows-amd64-Setup.exe": true,
		"MusicNet-Desktop-v0.1.103-windows-amd64-Setup.exe": false,
		"musicnet-0.1.99-Setup.exe":                         true,
		"musicnet-android-0.1.100.apk":                      true,
		"musicnet-android-0.1.101.apk":                      false,
		"notes.txt":                                         false,
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(pub, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{cfg: Config{DataDir: dataDir, Version: "0.1.103", Logf: func(string, ...any) {}}}
	s.cleanupPublishDir()
	for name, shouldBeRemoved := range files {
		_, err := os.Stat(filepath.Join(pub, name))
		exists := err == nil
		if shouldBeRemoved && exists {
			t.Errorf("旧文件应被清理: %s", name)
		}
		if !shouldBeRemoved && !exists {
			t.Errorf("应保留文件: %s", name)
		}
	}
}
