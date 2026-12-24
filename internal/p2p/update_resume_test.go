package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyUpdatePartial(t *testing.T) {
	parts := [][]byte{
		[]byte("block-one-data"),
		[]byte("block-two-data"),
		[]byte("block-three-data"),
	}
	blocks := make([]updateBlock, 0, len(parts))
	var off int64
	for _, p := range parts {
		sum := sha256.Sum256(p)
		blocks = append(blocks, updateBlock{offset: off, length: len(p), hash: hex.EncodeToString(sum[:])})
		off += int64(len(p))
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "pkg.part")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(off); err != nil {
		t.Fatal(err)
	}
	// 第 0、2 块已正确写入，第 1 块故意损坏，模拟断点续传时部分块无效。
	_, _ = f.WriteAt(parts[0], blocks[0].offset)
	_, _ = f.WriteAt([]byte("corrupted-block"), blocks[1].offset)
	_, _ = f.WriteAt(parts[2], blocks[2].offset)
	done, bytes := verifyUpdatePartial(f, blocks)
	if !done[0] || done[1] || !done[2] {
		t.Fatalf("done = %v, want [true false true]", done)
	}
	wantBytes := int64(len(parts[0]) + len(parts[2]))
	if bytes != wantBytes {
		t.Fatalf("resumed bytes = %d, want %d", bytes, wantBytes)
	}
}

func TestUpdateResumeMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pkg.part.meta")
	want := updateResumeMeta{Version: "0.1.40", Hash: "abc", FileName: "pkg.exe", Size: 12345}
	if err := writeUpdateResumeMeta(path, want); err != nil {
		t.Fatalf("write meta: %v", err)
	}
	got, ok := readUpdateResumeMeta(path)
	if !ok || got != want {
		t.Fatalf("read meta = %+v ok=%v, want %+v", got, ok, want)
	}
}
