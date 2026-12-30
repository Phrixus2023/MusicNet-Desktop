package library

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"musicnet/internal/model"
)

const (
	entityFavoriteTrack    = "favorite_track"
	entityFavoritePlaylist = "favorite_playlist"
	entityList             = "list"
	entityHistory          = "history"
	tombstoneMaxAgeDays    = 180
)

// SyncFavoriteTrack 是跨设备同步的收藏歌曲（含曲目快照与收藏时间）。
type SyncFavoriteTrack struct {
	Track     model.Track `json:"track"`
	CreatedAt int64       `json:"created_at"`
}

// SyncFavoritePlaylist 是跨设备同步的收藏歌单（含歌单快照与收藏时间）。
type SyncFavoritePlaylist struct {
	Playlist  model.Playlist `json:"playlist"`
	CreatedAt int64          `json:"created_at"`
}

// SyncList 是本机自建歌单及其完整曲目快照。
type SyncList struct {
	Key       string        `json:"key"`
	Name      string        `json:"name"`
	Cover     string        `json:"cover,omitempty"`
	SourceKey string        `json:"source_key,omitempty"`
	CreatedAt int64         `json:"created_at"`
	UpdatedAt int64         `json:"updated_at"`
	Tracks    []model.Track `json:"tracks"`
}

// SyncTombstone 记录本地删除操作，防止已删除条目从其他设备重新同步回来。
type SyncTombstone struct {
	Entity    string `json:"entity"`
	Key       string `json:"key"`
	DeletedAt int64  `json:"deleted_at"`
}

// SyncHistoryEntry 是跨设备同步的播放历史记录（同一曲目取较新的播放时间）。
type SyncHistoryEntry struct {
	Track    model.Track `json:"track"`
	PlayedAt int64       `json:"played_at"`
}

// SyncState 是用于自有设备间同步的曲库状态快照。
type SyncState struct {
	FavoriteTracks    []SyncFavoriteTrack    `json:"favorite_tracks"`
	FavoritePlaylists []SyncFavoritePlaylist `json:"favorite_playlists"`
	Lists             []SyncList             `json:"lists"`
	History           []SyncHistoryEntry     `json:"history,omitempty"`
	Tombstones        []SyncTombstone        `json:"tombstones"`
}

// SyncApplyResult 描述应用远程同步状态后本地实际发生的变化。
type SyncApplyResult struct {
	Changed                  bool `json:"changed"`
	AddedFavorites           int  `json:"added_favorites"`
	RemovedFavorites         int  `json:"removed_favorites"`
	AddedFavoritePlaylists   int  `json:"added_favorite_playlists"`
	RemovedFavoritePlaylists int  `json:"removed_favorite_playlists"`
	ImportedLists            int  `json:"imported_lists"`
	RemovedLists             int  `json:"removed_lists"`
	MergedHistory            int  `json:"merged_history"`
}

type sqlQueryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func recordTombstone(q sqlQueryer, entity, key string, deletedAt int64) {
	_ = recordTombstoneTx(q, entity, key, deletedAt)
}

func recordTombstoneTx(q sqlQueryer, entity, key string, deletedAt int64) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	_, err := q.Exec(`INSERT INTO sync_tombstones (entity, key, deleted_at) VALUES (?, ?, ?)
ON CONFLICT(entity, key) DO UPDATE SET deleted_at = MAX(sync_tombstones.deleted_at, excluded.deleted_at)`, entity, key, deletedAt)
	return err
}

func clearTombstone(q sqlQueryer, entity, key string) {
	_, _ = q.Exec(`DELETE FROM sync_tombstones WHERE entity = ? AND key = ?`, entity, key)
}

func clearTombstoneTx(q sqlQueryer, entity, key string) error {
	_, err := q.Exec(`DELETE FROM sync_tombstones WHERE entity = ? AND key = ?`, entity, key)
	return err
}

// ExportSyncState 导出自有设备同步所需的完整本地状态。
func (l *Library) ExportSyncState() (SyncState, error) {
	tx, err := l.db.Begin()
	if err != nil {
		return SyncState{}, err
	}
	defer tx.Rollback()
	st, err := syncExportFrom(tx)
	if err != nil {
		return SyncState{}, err
	}
	return st, nil
}

func syncExportFrom(q sqlQueryer) (SyncState, error) {
	st := SyncState{
		FavoriteTracks:    []SyncFavoriteTrack{},
		FavoritePlaylists: []SyncFavoritePlaylist{},
		Lists:             []SyncList{},
		Tombstones:        []SyncTombstone{},
	}
	rows, err := q.Query(`SELECT ` + trackCols + `, f.created_at FROM favorites f JOIN tracks t ON t.key = f.track_key ORDER BY f.created_at, f.track_key`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var t model.Track
		var fav bool
		var created int64
		if err := rows.Scan(&t.Key, &t.Source, &t.ID, &t.Name, &t.Artist, &t.Album, &t.Duration, &t.Cover, &t.Ext, &t.Bitrate, &t.Size, &t.Link, &t.Raw, &fav, &created); err != nil {
			rows.Close()
			return st, err
		}
		t.Favorite = true
		st.FavoriteTracks = append(st.FavoriteTracks, SyncFavoriteTrack{Track: t, CreatedAt: created})
	}
	rows.Close()

	rows, err = q.Query(`SELECT ` + playlistCols + `, f.created_at FROM playlist_favorites f JOIN playlists p ON p.key = f.playlist_key ORDER BY f.created_at, f.playlist_key`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var p model.Playlist
		var fav bool
		var created int64
		if err := rows.Scan(&p.Key, &p.Source, &p.ID, &p.Name, &p.Cover, &p.TrackCount, &p.Creator, &p.Description, &p.Raw, &fav, &created); err != nil {
			rows.Close()
			return st, err
		}
		p.Kind = model.KindOf(p.Key)
		p.Favorite = true
		st.FavoritePlaylists = append(st.FavoritePlaylists, SyncFavoritePlaylist{Playlist: p, CreatedAt: created})
	}
	rows.Close()

	lrows, err := q.Query(`SELECT key, name, cover, source_key, created_at, updated_at FROM lists ORDER BY key`)
	if err != nil {
		return st, err
	}
	var listRows []SyncList
	for lrows.Next() {
		var l SyncList
		if err := lrows.Scan(&l.Key, &l.Name, &l.Cover, &l.SourceKey, &l.CreatedAt, &l.UpdatedAt); err != nil {
			lrows.Close()
			return st, err
		}
		listRows = append(listRows, l)
	}
	lrows.Close()
	st.Lists = listRows
	for i := range st.Lists {
		items, ierr := listTracksFrom(q, st.Lists[i].Key)
		if ierr == nil {
			st.Lists[i].Tracks = items
		}
	}

	hrows, err := q.Query(`SELECT ` + trackCols + `, h.played_at FROM history h JOIN tracks t ON t.key = h.track_key
LEFT JOIN favorites f ON f.track_key = t.key ORDER BY h.played_at DESC LIMIT 500`)
	if err != nil {
		return st, err
	}
	for hrows.Next() {
		var t model.Track
		var fav bool
		var played int64
		if err := hrows.Scan(&t.Key, &t.Source, &t.ID, &t.Name, &t.Artist, &t.Album, &t.Duration, &t.Cover, &t.Ext, &t.Bitrate, &t.Size, &t.Link, &t.Raw, &fav, &played); err != nil {
			hrows.Close()
			return st, err
		}
		t.Favorite = fav
		if played > 0 {
			st.History = append(st.History, SyncHistoryEntry{Track: t, PlayedAt: played})
		}
	}
	hrows.Close()

	trows, err := q.Query(`SELECT entity, key, deleted_at FROM sync_tombstones ORDER BY entity, key`)
	if err != nil {
		return st, err
	}
	for trows.Next() {
		var ts SyncTombstone
		if err := trows.Scan(&ts.Entity, &ts.Key, &ts.DeletedAt); err == nil {
			st.Tombstones = append(st.Tombstones, ts)
		}
	}
	trows.Close()
	return st, nil
}

func listTracksFrom(q sqlQueryer, listKey string) ([]model.Track, error) {
	rows, err := q.Query(`SELECT `+trackCols+` FROM list_items i JOIN tracks t ON t.key = i.track_key
LEFT JOIN favorites f ON f.track_key = t.key WHERE i.list_key = ? ORDER BY i.pos`, listKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Track{}
	for rows.Next() {
		if t, err := scanTrack(rows); err == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func upsertPlaylistTx(tx *sql.Tx, p model.Playlist) error {
	if p.Key == "" || p.Name == "" {
		return errors.New("歌单快照无效")
	}
	now := time.Now().UnixMilli()
	_, err := tx.Exec(`INSERT INTO playlists (key, source, playlist_id, name, cover, track_count, creator, description, raw, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	name=excluded.name,
	cover=CASE WHEN excluded.cover <> '' THEN excluded.cover ELSE playlists.cover END,
	track_count=excluded.track_count, creator=excluded.creator,
	description=excluded.description, raw=CASE WHEN excluded.raw <> '' THEN excluded.raw ELSE playlists.raw END,
	updated_at=excluded.updated_at`,
		p.Key, p.Source, p.ID, p.Name, p.Cover, p.TrackCount, p.Creator, p.Description, p.Raw, now)
	return err
}

// ApplySyncState 合并远程设备同步状态：收藏与歌单按更新时间/删除墓碑解决冲突，本机与远程的新增条目会取并集。
func (l *Library) ApplySyncState(remote SyncState) (SyncApplyResult, error) {
	var res SyncApplyResult
	tx, err := l.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	local, err := syncExportFrom(tx)
	if err != nil {
		return res, err
	}

	favTracks := make(map[string]int64, len(local.FavoriteTracks))
	for _, f := range local.FavoriteTracks {
		favTracks[f.Track.Key] = f.CreatedAt
	}
	favPlaylists := make(map[string]int64, len(local.FavoritePlaylists))
	for _, f := range local.FavoritePlaylists {
		favPlaylists[f.Playlist.Key] = f.CreatedAt
	}
	localLists := make(map[string]SyncList, len(local.Lists))
	for _, l := range local.Lists {
		localLists[l.Key] = l
	}
	tombs := make(map[string]int64, len(local.Tombstones))
	for _, t := range local.Tombstones {
		tombs[t.Entity+"\x00"+t.Key] = t.DeletedAt
	}
	tombKey := func(entity, key string) string { return entity + "\x00" + key }

	// 1) 先合并删除墓碑，并删除被更新墓碑覆盖的本地收藏/歌单。
	for _, ts := range remote.Tombstones {
		entity := strings.TrimSpace(ts.Entity)
		key := strings.TrimSpace(ts.Key)
		if entity == "" || key == "" || ts.DeletedAt <= 0 {
			continue
		}
		ck := tombKey(entity, key)
		if ts.DeletedAt <= tombs[ck] {
			continue
		}
		if err := recordTombstoneTx(tx, entity, key, ts.DeletedAt); err != nil {
			return res, err
		}
		tombs[ck] = ts.DeletedAt
		res.Changed = true
		switch entity {
		case entityFavoriteTrack:
			if created, ok := favTracks[key]; ok && created <= ts.DeletedAt {
				if _, err := tx.Exec(`DELETE FROM favorites WHERE track_key = ?`, key); err != nil {
					return res, err
				}
				delete(favTracks, key)
				res.RemovedFavorites++
			}
		case entityFavoritePlaylist:
			if created, ok := favPlaylists[key]; ok && created <= ts.DeletedAt {
				if _, err := tx.Exec(`DELETE FROM playlist_favorites WHERE playlist_key = ?`, key); err != nil {
					return res, err
				}
				delete(favPlaylists, key)
				res.RemovedFavoritePlaylists++
			}
		case entityList:
			if l, ok := localLists[key]; ok && l.UpdatedAt <= ts.DeletedAt {
				if err := deleteListTx(tx, key); err != nil {
					return res, err
				}
				delete(localLists, key)
				res.RemovedLists++
			}
		case entityHistory:
			if key == "all" {
				if _, err := tx.Exec(`DELETE FROM history WHERE played_at <= ?`, ts.DeletedAt); err != nil {
					return res, err
				}
			}
		}
	}

	// 2) 合并远程收藏歌曲（并集；时间戳较新的墓碑优先）。
	for _, f := range remote.FavoriteTracks {
		t := f.Track
		key := strings.TrimSpace(t.Key)
		if key == "" || strings.TrimSpace(t.Name) == "" {
			continue
		}
		created := f.CreatedAt
		if created <= 0 {
			created = 1
		}
		if tomb, ok := tombs[tombKey(entityFavoriteTrack, key)]; ok && tomb >= created {
			continue
		}
		if cur, ok := favTracks[key]; ok && cur >= created {
			continue
		}
		t.Favorite = true
		if err := upsertTracksTx(tx, []model.Track{t}); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO favorites (track_key, created_at) VALUES (?, ?)
ON CONFLICT(track_key) DO UPDATE SET created_at = excluded.created_at`, key, created); err != nil {
			return res, err
		}
		favTracks[key] = created
		if _, ok := tombs[tombKey(entityFavoriteTrack, key)]; ok {
			if err := clearTombstoneTx(tx, entityFavoriteTrack, key); err != nil {
				return res, err
			}
			delete(tombs, tombKey(entityFavoriteTrack, key))
		}
		res.AddedFavorites++
		res.Changed = true
	}

	// 3) 合并远程收藏歌单。
	for _, f := range remote.FavoritePlaylists {
		p := f.Playlist
		key := strings.TrimSpace(p.Key)
		if key == "" || strings.TrimSpace(p.Name) == "" {
			continue
		}
		created := f.CreatedAt
		if created <= 0 {
			created = 1
		}
		if tomb, ok := tombs[tombKey(entityFavoritePlaylist, key)]; ok && tomb >= created {
			continue
		}
		if cur, ok := favPlaylists[key]; ok && cur >= created {
			continue
		}
		if err := upsertPlaylistTx(tx, p); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO playlist_favorites (playlist_key, created_at) VALUES (?, ?)
ON CONFLICT(playlist_key) DO UPDATE SET created_at = excluded.created_at`, key, created); err != nil {
			return res, err
		}
		favPlaylists[key] = created
		if _, ok := tombs[tombKey(entityFavoritePlaylist, key)]; ok {
			if err := clearTombstoneTx(tx, entityFavoritePlaylist, key); err != nil {
				return res, err
			}
			delete(tombs, tombKey(entityFavoritePlaylist, key))
		}
		res.AddedFavoritePlaylists++
		res.Changed = true
	}

	// 4) 合并远程自建歌单：整条歌单按 UpdatedAt 取较新版本，删除由墓碑决定。
	for _, rl := range remote.Lists {
		key := strings.TrimSpace(rl.Key)
		name := strings.TrimSpace(rl.Name)
		if key == "" || name == "" {
			continue
		}
		updated := rl.UpdatedAt
		if updated <= 0 {
			updated = 1
		}
		if tomb, ok := tombs[tombKey(entityList, key)]; ok && tomb >= updated {
			continue
		}
		if cur, ok := localLists[key]; ok && cur.UpdatedAt >= updated {
			continue
		}
		created := rl.CreatedAt
		if created <= 0 {
			created = updated
		}
		if _, err := tx.Exec(`INSERT INTO lists (key, name, cover, source_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET name = excluded.name,
	cover = CASE WHEN excluded.cover <> '' THEN excluded.cover ELSE lists.cover END,
	source_key = CASE WHEN excluded.source_key <> '' THEN excluded.source_key ELSE lists.source_key END,
	updated_at = MAX(lists.updated_at, excluded.updated_at)`,
			key, name, rl.Cover, strings.TrimSpace(rl.SourceKey), created, updated); err != nil {
			return res, err
		}
		if err := replaceListItemsTx(tx, key, rl.Tracks); err != nil {
			return res, err
		}
		localLists[key] = rl
		if _, ok := tombs[tombKey(entityList, key)]; ok {
			if err := clearTombstoneTx(tx, entityList, key); err != nil {
				return res, err
			}
			delete(tombs, tombKey(entityList, key))
		}
		res.ImportedLists++
		res.Changed = true
	}

	// 4b) 合并播放历史：同一曲目取较新的播放时间；清空记录（history/all 墓碑）之前的条目不恢复。
	clearAt := tombs[tombKey(entityHistory, "all")]
	localHist := map[string]int64{}
	hq, herr := tx.Query(`SELECT track_key, MAX(played_at) FROM history GROUP BY track_key`)
	if herr != nil {
		return res, herr
	}
	for hq.Next() {
		var k string
		var at int64
		if hq.Scan(&k, &at) == nil {
			localHist[k] = at
		}
	}
	hq.Close()
	merged := 0
	for _, he := range remote.History {
		t := he.Track
		key := strings.TrimSpace(t.Key)
		if key == "" || strings.TrimSpace(t.Name) == "" || he.PlayedAt <= 0 {
			continue
		}
		if clearAt > 0 && he.PlayedAt <= clearAt {
			continue
		}
		if cur, ok := localHist[key]; ok && cur >= he.PlayedAt {
			continue
		}
		if err := upsertTracksTx(tx, []model.Track{t}); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM history WHERE track_key = ?`, key); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO history (track_key, played_at) VALUES (?, ?)`, key, he.PlayedAt); err != nil {
			return res, err
		}
		localHist[key] = he.PlayedAt
		merged++
	}
	if merged > 0 {
		if _, err := tx.Exec(`DELETE FROM history WHERE id NOT IN (SELECT id FROM history ORDER BY played_at DESC, id DESC LIMIT 500)`); err != nil {
			return res, err
		}
		res.MergedHistory += merged
		res.Changed = true
	}

	// 5) 清理过期墓碑，避免无限增长。
	cutoff := time.Now().AddDate(0, 0, -tombstoneMaxAgeDays).UnixMilli()
	if _, err := tx.Exec(`DELETE FROM sync_tombstones WHERE deleted_at < ?`, cutoff); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

func deleteListTx(tx *sql.Tx, key string) error {
	if _, err := tx.Exec(`DELETE FROM list_items WHERE list_key = ?`, key); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM lists WHERE key = ?`, key)
	return err
}
