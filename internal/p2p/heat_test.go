package p2p

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHeatDedupPerNodePerDay(t *testing.T) {
	svc := &Service{heatPath: filepath.Join(t.TempDir(), "heat.json")}
	svc.heatFile = heatFile{Version: heatFileVersion, Tracks: map[string]*heatTrackRecord{}}
	now := time.Now()
	recs := make([]ServeRecord, 0, 20)
	for i := 0; i < 20; i++ {
		recs = append(recs, ServeRecord{
			At: now.UnixMilli(), PeerID: "peer-A", TrackHash: "hash1",
			Title: "测试曲", Artist: "测试歌手", Duration: 200, Bytes: 1024,
		})
	}
	svc.recordHeatBatch(recs)
	tracks := svc.localHeatTracks(now.Add(time.Minute))
	if len(tracks) != 1 || tracks[0].Listeners != 1 || tracks[0].Serves != 1 || tracks[0].Score != 110 {
		t.Fatalf("same node same day must count once: %+v", tracks)
	}

	// 同一节点第二天再取，按天数最多贡献 2 个节点日，但独立节点仍为 1。
	svc.recordHeatBatch([]ServeRecord{{
		At: now.AddDate(0, 0, -1).UnixMilli(), PeerID: "peer-A", TrackHash: "hash1",
		Title: "测试曲", Artist: "测试歌手", Duration: 200, Bytes: 1024,
	}})
	tracks = svc.localHeatTracks(now.Add(time.Minute))
	if len(tracks) != 1 || tracks[0].Listeners != 1 || tracks[0].Serves != 2 || tracks[0].Score != 120 {
		t.Fatalf("same node on another day should add one node-day: %+v", tracks)
	}

	// 另一个节点当天取用：独立节点 +1。
	svc.recordHeatBatch([]ServeRecord{{
		At: now.UnixMilli(), PeerID: "peer-B", TrackHash: "hash1",
		Title: "测试曲", Artist: "测试歌手", Duration: 200, Bytes: 1024,
	}})
	tracks = svc.localHeatTracks(now.Add(time.Minute))
	if len(tracks) != 1 || tracks[0].Listeners != 2 || tracks[0].Serves != 3 || tracks[0].Score != 230 {
		t.Fatalf("second node should count: %+v", tracks)
	}
}

func TestAggregateHeatDedupAcrossHosts(t *testing.T) {
	mk := func(node string, mask int) nodeHeatDoc {
		return nodeHeatDoc{Version: heatDocVersion, Node: node, Tracks: []nodeHeatTrack{{
			TrackHash: "hash1", Title: "同曲", Artist: "同歌手", Listeners: 1, Serves: 1,
			PeerDays: map[string]int{"peerAAA": mask},
		}}}
	}
	// 同一节点同一天从两个缓存节点各取一次，合并后只算 1 个节点日。
	tracks := aggregateHeatDocs([]nodeHeatDoc{mk("hostA", 1), mk("hostB", 1)})
	if len(tracks) != 1 || tracks[0].Listeners != 1 || tracks[0].Serves != 1 || tracks[0].Score != 110 {
		t.Fatalf("cross-host same day must dedup: %+v", tracks)
	}
	// 另一天（bit1）再取：节点数仍为 1，节点日累计为 2。
	tracks = aggregateHeatDocs([]nodeHeatDoc{mk("hostA", 1), mk("hostB", 2)})
	if len(tracks) != 1 || tracks[0].Listeners != 1 || tracks[0].Serves != 2 || tracks[0].Score != 120 {
		t.Fatalf("different days union should count 2 node-days: %+v", tracks)
	}
}
