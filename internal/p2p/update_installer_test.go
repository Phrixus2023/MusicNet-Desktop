package p2p

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindUpdateInstallerAcceptsP2PSharedName(t *testing.T) {
	dataDir := t.TempDir()
	publishDir := filepath.Join(dataDir, "updates", "publish")
	if err := os.MkdirAll(publishDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(publishDir, "musicnet-0.1.15-Setup.exe")
	if err := os.WriteFile(pkg, []byte("setup"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{cfg: Config{DataDir: dataDir}}
	got := s.findUpdateInstaller(filepath.Join(t.TempDir(), "musicnet.exe"), "0.1.15")
	if got != pkg {
		t.Fatalf("findUpdateInstaller = %q, want %q", got, pkg)
	}
}

func TestFindUpdateInstallerAcceptsReleaseAssetName(t *testing.T) {
	dataDir := t.TempDir()
	publishDir := filepath.Join(dataDir, "updates", "publish")
	if err := os.MkdirAll(publishDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(publishDir, "MusicNet-Desktop-v0.1.16-windows-amd64-Setup.exe")
	if err := os.WriteFile(pkg, []byte("setup"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{cfg: Config{DataDir: dataDir}}
	got := s.findUpdateInstaller(filepath.Join(t.TempDir(), "musicnet.exe"), "0.1.16")
	if got != pkg {
		t.Fatalf("findUpdateInstaller = %q, want %q", got, pkg)
	}
}

func TestFindUpdateInstallerIgnoresOtherVersions(t *testing.T) {
	dataDir := t.TempDir()
	publishDir := filepath.Join(dataDir, "updates", "publish")
	if err := os.MkdirAll(publishDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(publishDir, "musicnet-0.1.1-Setup.exe"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(publishDir, "MusicNet-Desktop-v0.1.15-windows-amd64-Setup.exe"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{cfg: Config{DataDir: dataDir}}
	if got := s.findUpdateInstaller(filepath.Join(t.TempDir(), "musicnet.exe"), "0.1.16"); got != "" {
		t.Fatalf("findUpdateInstaller = %q, want empty", got)
	}
}
