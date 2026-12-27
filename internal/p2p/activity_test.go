package p2p

import (
	"testing"
	"time"

	"musicnet/internal/cache"
)

func TestCatalogLookupUsesCacheAndSkipsBackoff(t *testing.T) {
	now := time.Now()
	cat := &cache.Catalog{Tracks: map[string]*cache.Meta{"k": {Key: "k"}}}
	s := &Service{peers: map[string]*peerState{
		"p1": {id: "p1", catalog: cat, catalogAt: now},
		"p2": {id: "p2", catalogFailAt: now},
	}}
	cats, pending := s.loadCatalogs([]string{"p1", "p2"})
	if pending != nil {
		t.Fatal("cached/backoff peers should not trigger pending lookups")
	}
	if cats["p1"] != cat || cats["p2"] != nil {
		t.Fatalf("unexpected catalogs: %+v", cats)
	}
}

func TestWaitCatalogResultsHonorsBudget(t *testing.T) {
	ch := make(chan catalogLookupResult, 1)
	start := time.Now()
	got := waitCatalogResults(map[string]*cache.Catalog{}, ch, 40*time.Millisecond)
	if len(got) != 0 {
		t.Fatalf("unexpected results: %+v", got)
	}
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Fatalf("waitCatalogResults blocked too long: %v", d)
	}
}
