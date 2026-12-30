package cache

import (
	"encoding/binary"
	"math"
	"testing"

	"musicnet/internal/fingerprint"
)

func fpPCM() []byte {
	const sr = 8000
	total := 70 * 2000
	buf := make([]byte, total*2)
	for i := 0; i < total; i++ {
		pat := 0.25 + 0.75*math.Abs(math.Sin(float64(i/2000)*0.37))
		v := int16(pat * math.Sin(2*math.Pi*220*float64(i)/sr) * 32767)
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
	}
	return buf
}

func TestFingerprintAliasReusesExistingAudio(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	data := capTestData(3, 300*1024)
	meta, err := s.Add(data, Meta{Key: "netease:a", Ext: "mp3", Title: "原曲", Artist: "歌手"})
	if err != nil {
		t.Fatal(err)
	}
	if pending := s.UnfingerprintedHashes(); len(pending) != 1 || pending[0] != meta.Hash {
		t.Fatalf("unfingerprinted hashes=%v want [%s]", pending, meta.Hash)
	}
	if s.Suffix(meta.Hash) != "mp3" {
		t.Fatalf("suffix=%q want mp3", s.Suffix(meta.Hash))
	}
	fp := fingerprint.FromPCM(fpPCM())
	if fp == "" {
		t.Fatal("fingerprint should not be empty")
	}
	if err := s.SetFingerprint(meta.Hash, fp); err != nil {
		t.Fatal(err)
	}
	found, ok := s.FindByFingerprint(fp, "")
	if !ok || found.Hash != meta.Hash {
		t.Fatalf("expected fingerprint match for %s, got %+v", meta.Hash, found)
	}
	alias, err := s.AddAlias(Meta{Key: "qq:a", Ext: "mp3", Title: "同曲别名", Artist: "歌手"}, meta.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if alias.Hash != meta.Hash {
		t.Fatalf("alias hash=%s want %s", alias.Hash, meta.Hash)
	}
	if got, ok := s.Available("qq:a"); !ok || got.Hash != meta.Hash {
		t.Fatalf("alias entry should resolve to existing audio: %+v %v", got, ok)
	}
	if n := s.FingerprintCount(); n != 1 {
		t.Fatalf("FingerprintCount counts distinct audio hashes, got %d want 1", n)
	}
	groups := s.FingerprintGroups()
	if len(groups) != 1 || len(groups[0].Tracks) != 2 {
		t.Fatalf("expected one duplicate group with 2 tracks, got %+v", groups)
	}
	if pending := s.UnfingerprintedHashes(); len(pending) != 0 {
		t.Fatalf("aliases share fingerprint, pending=%v want empty", pending)
	}
}
