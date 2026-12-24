package p2p

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFilterUpdateServesDropsLegacyManifestQueries(t *testing.T) {
	in := []UpdateServeRecord{
		{ID: 4, Version: "0.1.25", PeerID: "peer-a", Bytes: 9367777, Blocks: 289},
		{ID: 3, Version: "0.1.25", PeerID: "peer-a", Bytes: 666, Blocks: 2},
		{ID: 2, Version: "0.1.24", PeerID: "peer-b", Bytes: 32768, Blocks: 1},
		{ID: 1, Version: "0.1.24", PeerID: "peer-b", Bytes: 300, Blocks: 1},
	}
	got := filterUpdateServes(in)
	if len(got) != 2 {
		t.Fatalf("filterUpdateServes len=%d, want 2: %+v", len(got), got)
	}
	if got[0].ID != 4 || got[1].ID != 2 {
		t.Fatalf("filterUpdateServes kept wrong records: %+v", got)
	}
}

func TestLoadUpdateHistoryCleansLegacyManifestServes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	data := `{
	  "version": 1,
	  "next_id": 2,
	  "downloads": [],
	  "serves": [
	    {"id": 2, "at": 2000, "peer_id": "peer-a", "version": "0.1.25", "bytes": 666, "blocks": 2},
	    {"id": 1, "at": 1000, "peer_id": "peer-b", "version": "0.1.25", "bytes": 9367777, "blocks": 289}
	  ]
	}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{updHistPath: path}
	s.loadUpdateHistory()
	if len(s.updHist.Serves) != 1 || s.updHist.Serves[0].ID != 1 {
		t.Fatalf("legacy manifest serves not filtered: %+v", s.updHist.Serves)
	}
}
