// Package library 是 MusicNet 的本地曲库：歌曲快照、收藏（歌曲/歌单）、
// 本机自建列表、歌单条目、播放历史、曲目→缓存哈希映射。存储使用纯 Go 的 SQLite（modernc）。
package library

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"musicnet/internal/model"
)

// Library 封装 SQLite 数据库。
type Library struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS tracks (
	key TEXT PRIMARY KEY,
	source TEXT NOT NULL,
	track_id TEXT NOT NULL,
	name TEXT NOT NULL,
	artist TEXT NOT NULL DEFAULT '',
	album TEXT NOT NULL DEFAULT '',
	duration INTEGER NOT NULL DEFAULT 0,
	cover TEXT NOT NULL DEFAULT '',
	ext TEXT NOT NULL DEFAULT '',
	bitrate INTEGER NOT NULL DEFAULT 0,
	size INTEGER NOT NULL DEFAULT 0,
	link TEXT NOT NULL DEFAULT '',
	raw TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS favorites (
	track_key TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS playlists (
	key TEXT PRIMARY KEY,
	source TEXT NOT NULL,
	playlist_id TEXT NOT NULL,
	name TEXT NOT NULL,
	cover TEXT NOT NULL DEFAULT '',
	track_count INTEGER NOT NULL DEFAULT 0,
	creator TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	raw TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS playlist_favorites (
	playlist_key TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS playlist_items (
	playlist_key TEXT NOT NULL,
	pos INTEGER NOT NULL,
	track_key TEXT NOT NULL,
	PRIMARY KEY (playlist_key, pos)
);
CREATE TABLE IF NOT EXISTS history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	track_key TEXT NOT NULL,
	played_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS track_cache (
	track_key TEXT PRIMARY KEY,
	audio_hash TEXT NOT NULL,
	quality TEXT NOT NULL DEFAULT '',
	saved_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS lists (
	key TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	cover TEXT NOT NULL DEFAULT '',
	source_key TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS list_items (
	list_key TEXT NOT NULL,
	pos INTEGER NOT NULL,
	track_key TEXT NOT NULL,
	PRIMARY KEY (list_key, pos)
);
CREATE TABLE IF NOT EXISTS sync_tombstones (
	entity TEXT NOT NULL,
	key TEXT NOT NULL,
	deleted_at INTEGER NOT NULL,
	PRIMARY KEY (entity, key)
);
CREATE TABLE IF NOT EXISTS offline_playlists (
	playlist_key TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS seed_whitelist_playlists (
	playlist_key TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
`

// Open 打开（或创建）数据库。
func Open(dir string) (*Library, error) {
	path := filepath.Join(dir, "musicnet.db")
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化数据库失败: %w", err)
	}
	return &Library{db: db}, nil
}

// Close 关闭数据库。
func (l *Library) Close() error { return l.db.Close() }

// ---------- 歌曲 ----------

const trackCols = `t.key, t.source, t.track_id, t.name, t.artist, t.album, t.duration, t.cover, t.ext, t.bitrate, t.size, t.link, t.raw, (f.track_key IS NOT NULL)`

func scanTrack(sc interface{ Scan(...any) error }) (model.Track, error) {
	var t model.Track
	err := sc.Scan(&t.Key, &t.Source, &t.ID, &t.Name, &t.Artist, &t.Album, &t.Duration, &t.Cover, &t.Ext, &t.Bitrate, &t.Size, &t.Link, &t.Raw, &t.Favorite)
	return t, err
}

func upsertTracksTx(tx *sql.Tx, tracks []model.Track) error {
	if len(tracks) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`INSERT INTO tracks (key, source, track_id, name, artist, album, duration, cover, ext, bitrate, size, link, raw, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	name=excluded.name, artist=excluded.artist, album=excluded.album, duration=excluded.duration,
	cover=excluded.cover, ext=excluded.ext, bitrate=excluded.bitrate, size=excluded.size,
	link=excluded.link, raw=CASE WHEN excluded.raw <> '' THEN excluded.raw ELSE tracks.raw END,
	updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	for _, t := range tracks {
		if t.Key == "" || t.Name == "" {
			continue
		}
		if _, err := stmt.Exec(t.Key, t.Source, t.ID, t.Name, t.Artist, t.Album, t.Duration, t.Cover, t.Ext, t.Bitrate, t.Size, t.Link, t.Raw, now); err != nil {
			return err
		}
	}
	return nil
}

// UpsertTracks 把搜索/歌单结果写入曲库快照（不改动收藏状态）。
func (l *Library) UpsertTracks(tracks []model.Track) error {
	if len(tracks) == 0 {
		return nil
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upsertTracksTx(tx, tracks); err != nil {
		return err
	}
	return tx.Commit()
}

// UpsertTrack 写入单曲快照。
func (l *Library) UpsertTrack(t model.Track) error { return l.UpsertTracks([]model.Track{t}) }

// GetTrack 按键取歌曲（含收藏标记）。
func (l *Library) GetTrack(key string) (model.Track, bool) {
	row := l.db.QueryRow(`SELECT `+trackCols+` FROM tracks t LEFT JOIN favorites f ON f.track_key = t.key WHERE t.key = ?`, key)
	t, err := scanTrack(row)
	if err != nil {
		return model.Track{}, false
	}
	return t, true
}

func (l *Library) tracksByKeys(keys []string) []model.Track {
	out := make([]model.Track, 0, len(keys))
	for _, k := range keys {
		if t, ok := l.GetTrack(k); ok {
			out = append(out, t)
		}
	}
	return out
}

// ---------- 收藏歌曲 ----------

// ToggleFavoriteTrack 切换歌曲收藏，返回切换后的状态。
func (l *Library) ToggleFavoriteTrack(key string) (bool, error) {
	var exists int
	if err := l.db.QueryRow(`SELECT COUNT(*) FROM favorites WHERE track_key = ?`, key).Scan(&exists); err != nil {
		return false, err
	}
	if exists > 0 {
		if _, err := l.db.Exec(`DELETE FROM favorites WHERE track_key = ?`, key); err != nil {
			return false, err
		}
		recordTombstone(l.db, entityFavoriteTrack, key, time.Now().UnixMilli())
		return false, nil
	}
	if _, err := l.db.Exec(`INSERT INTO favorites (track_key, created_at) VALUES (?, ?)`, key, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	clearTombstone(l.db, entityFavoriteTrack, key)
	return true, nil
}

// FavoriteTracks 返回收藏的歌曲（按收藏时间倒序）。
func (l *Library) FavoriteTracks() []model.Track {
	rows, err := l.db.Query(`SELECT ` + trackCols + ` FROM favorites f JOIN tracks t ON t.key = f.track_key ORDER BY f.created_at DESC`)
	if err != nil {
		return []model.Track{}
	}
	defer rows.Close()
	out := []model.Track{}
	for rows.Next() {
		if t, err := scanTrack(rows); err == nil {
			t.Favorite = true
			out = append(out, t)
		}
	}
	return out
}

// ---------- 歌单 ----------

const playlistCols = `p.key, p.source, p.playlist_id, p.name, p.cover, p.track_count, p.creator, p.description, p.raw, (f.playlist_key IS NOT NULL)`

func scanPlaylist(sc interface{ Scan(...any) error }) (model.Playlist, error) {
	var p model.Playlist
	err := sc.Scan(&p.Key, &p.Source, &p.ID, &p.Name, &p.Cover, &p.TrackCount, &p.Creator, &p.Description, &p.Raw, &p.Favorite)
	p.Kind = model.KindOf(p.Key)
	return p, err
}

// UpsertPlaylists 写入歌单快照。
func (l *Library) UpsertPlaylists(pls []model.Playlist) error {
	for _, p := range pls {
		if p.Key == "" || p.Name == "" {
			continue
		}
		if _, err := l.db.Exec(`INSERT INTO playlists (key, source, playlist_id, name, cover, track_count, creator, description, raw, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	name=excluded.name,
	cover=CASE WHEN excluded.cover <> '' THEN excluded.cover ELSE playlists.cover END,
	track_count=excluded.track_count, creator=excluded.creator,
	description=excluded.description, raw=CASE WHEN excluded.raw <> '' THEN excluded.raw ELSE playlists.raw END,
	updated_at=excluded.updated_at`,
			p.Key, p.Source, p.ID, p.Name, p.Cover, p.TrackCount, p.Creator, p.Description, p.Raw, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// GetPlaylist 按键取歌单（含收藏标记）。歌单封面缺失时用首首有封面的曲目兜底。
func (l *Library) GetPlaylist(key string) (model.Playlist, bool) {
	row := l.db.QueryRow(`SELECT `+playlistCols+` FROM playlists p LEFT JOIN playlist_favorites f ON f.playlist_key = p.key WHERE p.key = ?`, key)
	p, err := scanPlaylist(row)
	if err != nil {
		return model.Playlist{}, false
	}
	l.fillPlaylistCover(&p)
	return p, true
}

// fillPlaylistCover 在歌单没有封面时，从歌单曲目中取第一张非空封面并回写快照。
func (l *Library) fillPlaylistCover(p *model.Playlist) {
	if p == nil || strings.TrimSpace(p.Cover) != "" || p.Key == "" {
		return
	}
	var cover string
	if err := l.db.QueryRow(`SELECT t.cover FROM playlist_items i JOIN tracks t ON t.key = i.track_key
WHERE i.playlist_key = ? AND t.cover <> '' ORDER BY i.pos LIMIT 1`, p.Key).Scan(&cover); err != nil {
		return
	}
	cover = strings.TrimSpace(cover)
	if cover == "" {
		return
	}
	p.Cover = cover
	_, _ = l.db.Exec(`UPDATE playlists SET cover = ? WHERE key = ? AND (cover IS NULL OR cover = '')`, cover, p.Key)
}

// FillPlaylistCover 为单条歌单补全缺失封面（供搜索接口对已有本地快照做兜底）。
func (l *Library) FillPlaylistCover(p *model.Playlist) { l.fillPlaylistCover(p) }

// ReplacePlaylistItems 用新的歌曲键列表整体替换歌单条目。
func (l *Library) ReplacePlaylistItems(plKey string, tracks []model.Track) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upsertTracksTx(tx, tracks); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM playlist_items WHERE playlist_key = ?`, plKey); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO playlist_items (playlist_key, pos, track_key) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	cover := ""
	for i, t := range tracks {
		if _, err := stmt.Exec(plKey, i, t.Key); err != nil {
			return err
		}
		if cover == "" && strings.TrimSpace(t.Cover) != "" {
			cover = t.Cover
		}
	}
	if cover != "" {
		if _, err := tx.Exec(`UPDATE playlists SET cover = ? WHERE key = ? AND (cover IS NULL OR cover = '')`, cover, plKey); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PlaylistItems 返回歌单内的歌曲（按顺序）。
func (l *Library) PlaylistItems(plKey string) []model.Track {
	rows, err := l.db.Query(`SELECT track_key FROM playlist_items WHERE playlist_key = ? ORDER BY pos`, plKey)
	if err != nil {
		return nil
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	return l.tracksByKeys(keys)
}

// ToggleFavoritePlaylist 切换歌单收藏。
func (l *Library) ToggleFavoritePlaylist(key string) (bool, error) {
	var exists int
	if err := l.db.QueryRow(`SELECT COUNT(*) FROM playlist_favorites WHERE playlist_key = ?`, key).Scan(&exists); err != nil {
		return false, err
	}
	if exists > 0 {
		if _, err := l.db.Exec(`DELETE FROM playlist_favorites WHERE playlist_key = ?`, key); err != nil {
			return false, err
		}
		recordTombstone(l.db, entityFavoritePlaylist, key, time.Now().UnixMilli())
		return false, nil
	}
	if _, err := l.db.Exec(`INSERT INTO playlist_favorites (playlist_key, created_at) VALUES (?, ?)`, key, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	clearTombstone(l.db, entityFavoritePlaylist, key)
	return true, nil
}

// FavoritePlaylists 返回收藏的歌单（按收藏时间倒序）。
func (l *Library) FavoritePlaylists() []model.Playlist {
	rows, err := l.db.Query(`SELECT ` + playlistCols + ` FROM playlist_favorites f JOIN playlists p ON p.key = f.playlist_key ORDER BY f.created_at DESC`)
	if err != nil {
		return []model.Playlist{}
	}
	out := []model.Playlist{}
	for rows.Next() {
		if p, err := scanPlaylist(rows); err == nil {
			p.Favorite = true
			out = append(out, p)
		}
	}
	rows.Close()
	for i := range out {
		l.fillPlaylistCover(&out[i])
	}
	return out
}

// ---------- 播放历史 ----------

// AddHistory 记录一次播放（60 秒内重复的同一首只记一次），并裁到最近 500 条。
func (l *Library) AddHistory(key string) error {
	now := time.Now().UnixMilli()
	var lastKey string
	var lastAt int64
	err := l.db.QueryRow(`SELECT track_key, played_at FROM history ORDER BY id DESC LIMIT 1`).Scan(&lastKey, &lastAt)
	if err == nil && lastKey == key && now-lastAt < 60_000 {
		return nil
	}
	if _, err := l.db.Exec(`INSERT INTO history (track_key, played_at) VALUES (?, ?)`, key, now); err != nil {
		return err
	}
	_, err = l.db.Exec(`DELETE FROM history WHERE id NOT IN (SELECT id FROM history ORDER BY id DESC LIMIT 500)`)
	return err
}

// History 返回最近 limit 条播放历史。
func (l *Library) History(limit int) []model.HistoryEntry {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := l.db.Query(`SELECT track_key, played_at FROM history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return []model.HistoryEntry{}
	}
	type row struct {
		key string
		at  int64
	}
	var list []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.key, &r.at) == nil {
			list = append(list, r)
		}
	}
	rows.Close()
	out := make([]model.HistoryEntry, 0, len(list))
	for _, r := range list {
		if t, ok := l.GetTrack(r.key); ok {
			out = append(out, model.HistoryEntry{Track: t, PlayedAt: r.at})
		}
	}
	return out
}

// ClearHistory 清空播放历史，并记录墓碑使其他同步设备也清空。
func (l *Library) ClearHistory() error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM history`); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	if err := recordTombstoneTx(tx, entityHistory, "all", now); err != nil {
		return err
	}
	return tx.Commit()
}

// ProtectedTrackKeys 返回自动清理缓存时不应淘汰的曲目键集合：
// 收藏歌曲、收藏歌单曲目、我的歌单曲目、离线歌单曲目以及最近 50 条播放历史。
func (l *Library) ProtectedTrackKeys() map[string]bool {
	out := map[string]bool{}
	queries := []string{
		`SELECT track_key FROM favorites`,
		`SELECT track_key FROM list_items`,
		`SELECT pi.track_key FROM playlist_items pi JOIN playlist_favorites pf ON pf.playlist_key = pi.playlist_key`,
		`SELECT li.track_key FROM list_items li JOIN offline_playlists o ON o.playlist_key = li.list_key AND o.kind = 'list'`,
		`SELECT pi.track_key FROM playlist_items pi JOIN offline_playlists o ON o.playlist_key = pi.playlist_key AND o.kind != 'list'`,
		`SELECT track_key FROM history ORDER BY id DESC LIMIT 50`,
	}
	for _, q := range queries {
		rows, err := l.db.Query(q)
		if err != nil {
			continue
		}
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil && strings.TrimSpace(k) != "" {
				out[k] = true
			}
		}
		rows.Close()
	}
	return out
}

// OfflinePlaylist 是一条被标记为离线保存的歌单记录。
type OfflinePlaylist struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"` // list=我的歌单，playlist=在线歌单/专辑
	CreatedAt int64  `json:"created_at"`
}

// SetOfflinePlaylist 添加或移除离线歌单标记。
func (l *Library) SetOfflinePlaylist(key, kind string, offline bool) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("缺少歌单 key")
	}
	if !offline {
		_, err := l.db.Exec(`DELETE FROM offline_playlists WHERE playlist_key = ?`, key)
		return err
	}
	if kind != "list" {
		kind = "playlist"
	}
	_, err := l.db.Exec(`INSERT INTO offline_playlists (playlist_key, kind, created_at) VALUES (?, ?, ?)
ON CONFLICT(playlist_key) DO UPDATE SET kind=excluded.kind`, key, kind, time.Now().UnixMilli())
	return err
}

// OfflinePlaylists 返回全部离线歌单记录（按添加时间正序）。
func (l *Library) OfflinePlaylists() []OfflinePlaylist {
	rows, err := l.db.Query(`SELECT playlist_key, kind, created_at FROM offline_playlists ORDER BY created_at ASC, playlist_key ASC`)
	if err != nil {
		return []OfflinePlaylist{}
	}
	defer rows.Close()
	out := []OfflinePlaylist{}
	for rows.Next() {
		var o OfflinePlaylist
		if rows.Scan(&o.Key, &o.Kind, &o.CreatedAt) == nil {
			out = append(out, o)
		}
	}
	return out
}

// OfflinePlaylistTracks 返回某个离线歌单包含的曲目（按歌单顺序）。
func (l *Library) OfflinePlaylistTracks(o OfflinePlaylist) []model.Track {
	if o.Kind == "list" {
		return l.ListItems(o.Key)
	}
	return l.PlaylistItems(o.Key)
}

// WhitelistPlaylist 是做种白名单中的一个歌单引用。
type WhitelistPlaylist struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	CreatedAt int64  `json:"created_at"`
}

// SetSeedWhitelistPlaylist 添加或移除做种白名单歌单。
func (l *Library) SetSeedWhitelistPlaylist(key, kind string, on bool) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("缺少歌单 key")
	}
	if !on {
		_, err := l.db.Exec(`DELETE FROM seed_whitelist_playlists WHERE playlist_key = ?`, key)
		return err
	}
	if kind != "list" {
		kind = "playlist"
	}
	_, err := l.db.Exec(`INSERT INTO seed_whitelist_playlists (playlist_key, kind, created_at) VALUES (?, ?, ?)
ON CONFLICT(playlist_key) DO UPDATE SET kind=excluded.kind`, key, kind, time.Now().UnixMilli())
	return err
}

// SeedWhitelistPlaylists 返回全部做种白名单歌单。
func (l *Library) SeedWhitelistPlaylists() []WhitelistPlaylist {
	rows, err := l.db.Query(`SELECT playlist_key, kind, created_at FROM seed_whitelist_playlists ORDER BY created_at ASC, playlist_key ASC`)
	if err != nil {
		return []WhitelistPlaylist{}
	}
	defer rows.Close()
	out := []WhitelistPlaylist{}
	for rows.Next() {
		var o WhitelistPlaylist
		if rows.Scan(&o.Key, &o.Kind, &o.CreatedAt) == nil {
			out = append(out, o)
		}
	}
	return out
}

// WhitelistPlaylistTracks 返回白名单歌单里的曲目。
func (l *Library) WhitelistPlaylistTracks(o WhitelistPlaylist) []model.Track {
	if o.Kind == "list" {
		return l.ListItems(o.Key)
	}
	return l.PlaylistItems(o.Key)
}

// ---------- 曲目 → 缓存 ----------

// SetTrackCache 记录某首歌对应的本地缓存音频哈希。
func (l *Library) SetTrackCache(trackKey, audioHash, quality string) error {
	_, err := l.db.Exec(`INSERT INTO track_cache (track_key, audio_hash, quality, saved_at) VALUES (?, ?, ?, ?)
ON CONFLICT(track_key) DO UPDATE SET audio_hash=excluded.audio_hash, quality=excluded.quality, saved_at=excluded.saved_at`,
		trackKey, audioHash, quality, time.Now().UnixMilli())
	return err
}

// ClearTrackCache 清除某首歌的本地缓存映射（删除缓存文件后调用）。
func (l *Library) ClearTrackCache(trackKey string) error {
	_, err := l.db.Exec(`DELETE FROM track_cache WHERE track_key = ?`, trackKey)
	return err
}

// GetTrackCache 查询某首歌的本地缓存哈希。
func (l *Library) GetTrackCache(trackKey string) (hash, quality string, ok bool) {
	err := l.db.QueryRow(`SELECT audio_hash, quality FROM track_cache WHERE track_key = ?`, trackKey).Scan(&hash, &quality)
	if err != nil {
		return "", "", false
	}
	return strings.TrimSpace(hash), quality, hash != ""
}

// CountTracks 返回曲库中的歌曲总数（调试/状态用）。
func (l *Library) CountTracks() int {
	var n int
	_ = l.db.QueryRow(`SELECT COUNT(*) FROM tracks`).Scan(&n)
	return n
}

// ---------- 本机列表（用户自建歌单） ----------

const listCols = `l.key, l.name, l.cover, l.source_key, l.created_at, l.updated_at,
	(SELECT COUNT(*) FROM list_items i WHERE i.list_key = l.key)`

func scanList(sc interface{ Scan(...any) error }) (model.LocalList, error) {
	var p model.LocalList
	err := sc.Scan(&p.Key, &p.Name, &p.Cover, &p.SourceKey, &p.CreatedAt, &p.UpdatedAt, &p.TrackCount)
	return p, err
}

func newListKey() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("local:%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("local:%d%s", time.Now().UnixMilli(), hex.EncodeToString(b[:]))
}

func (l *Library) fillListCover(p *model.LocalList) {
	if p == nil || strings.TrimSpace(p.Cover) != "" || p.Key == "" {
		return
	}
	var cover string
	if err := l.db.QueryRow(`SELECT t.cover FROM list_items i JOIN tracks t ON t.key = i.track_key
WHERE i.list_key = ? AND t.cover <> '' ORDER BY i.pos LIMIT 1`, p.Key).Scan(&cover); err != nil {
		return
	}
	cover = strings.TrimSpace(cover)
	if cover == "" {
		return
	}
	p.Cover = cover
	_, _ = l.db.Exec(`UPDATE lists SET cover = ? WHERE key = ? AND (cover IS NULL OR cover = '')`, cover, p.Key)
}

// Lists 返回全部本机歌单（最近更新在前）。封面缺失时从歌单曲目里补全。
func (l *Library) Lists() []model.LocalList {
	rows, err := l.db.Query(`SELECT ` + listCols + ` FROM lists l ORDER BY l.updated_at DESC, l.created_at DESC`)
	if err != nil {
		return []model.LocalList{}
	}
	out := []model.LocalList{}
	for rows.Next() {
		if p, err := scanList(rows); err == nil {
			out = append(out, p)
		}
	}
	rows.Close()
	for i := range out {
		l.fillListCover(&out[i])
	}
	return out
}

// GetList 按键取本机歌单。
func (l *Library) GetList(key string) (model.LocalList, bool) {
	row := l.db.QueryRow(`SELECT `+listCols+` FROM lists l WHERE l.key = ?`, key)
	p, err := scanList(row)
	if err != nil {
		return model.LocalList{}, false
	}
	l.fillListCover(&p)
	return p, true
}

// FindListBySource 查找由某个在线歌单收藏而来的歌单（用于去重）。
func (l *Library) FindListBySource(sourceKey string) (model.LocalList, bool) {
	if strings.TrimSpace(sourceKey) == "" {
		return model.LocalList{}, false
	}
	row := l.db.QueryRow(`SELECT `+listCols+` FROM lists l WHERE l.source_key = ? ORDER BY l.created_at ASC LIMIT 1`, sourceKey)
	p, err := scanList(row)
	if err != nil {
		return model.LocalList{}, false
	}
	l.fillListCover(&p)
	return p, true
}

// CreateList 新建列表并写入初始曲目（tracks 可为空）。返回新列表。
func (l *Library) CreateList(name, cover, sourceKey string, tracks []model.Track) (model.LocalList, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.LocalList{}, errors.New("歌单名称不能为空")
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	if cover == "" {
		for _, t := range tracks {
			if t.Cover != "" {
				cover = t.Cover
				break
			}
		}
	}
	now := time.Now().UnixMilli()
	p := model.LocalList{Key: newListKey(), Name: name, Cover: cover, SourceKey: strings.TrimSpace(sourceKey), CreatedAt: now, UpdatedAt: now}
	tx, err := l.db.Begin()
	if err != nil {
		return model.LocalList{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO lists (key, name, cover, source_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.Key, p.Name, p.Cover, p.SourceKey, p.CreatedAt, p.UpdatedAt); err != nil {
		return model.LocalList{}, err
	}
	if err := replaceListItemsTx(tx, p.Key, tracks); err != nil {
		return model.LocalList{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.LocalList{}, err
	}
	if got, ok := l.GetList(p.Key); ok {
		return got, nil
	}
	return p, nil
}

// RenameList 重命名列表。
func (l *Library) RenameList(key, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("歌单名称不能为空")
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	res, err := l.db.Exec(`UPDATE lists SET name = ?, updated_at = ? WHERE key = ?`, name, time.Now().UnixMilli(), key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("歌单不存在")
	}
	return nil
}

// DeleteList 删除列表及其全部条目。
func (l *Library) DeleteList(key string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lists WHERE key = ?`, key).Scan(&existed); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM list_items WHERE list_key = ?`, key); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM lists WHERE key = ?`, key); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM offline_playlists WHERE playlist_key = ?`, key); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM seed_whitelist_playlists WHERE playlist_key = ?`, key); err != nil {
		return err
	}
	if existed > 0 {
		if err := recordTombstoneTx(tx, entityList, key, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReplaceListItems 用新的曲目快照整体替换某个本机列表的条目（用于重新导入）。
func (l *Library) ReplaceListItems(key string, tracks []model.Track) error {
	old, ok := l.GetList(key)
	if !ok {
		return errors.New("歌单不存在")
	}
	cover := old.Cover
	if cover == "" {
		for _, t := range tracks {
			if t.Cover != "" {
				cover = t.Cover
				break
			}
		}
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceListItemsTx(tx, key, tracks); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE lists SET cover = ?, updated_at = ? WHERE key = ?`, cover, time.Now().UnixMilli(), key); err != nil {
		return err
	}
	return tx.Commit()
}

// ListItems 返回列表内的歌曲（按顺序）。
func (l *Library) ListItems(key string) []model.Track {
	rows, err := l.db.Query(`SELECT track_key FROM list_items WHERE list_key = ? ORDER BY pos`, key)
	if err != nil {
		return nil
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	return l.tracksByKeys(keys)
}

// AppendListItems 把曲目追加到列表末尾（已存在的跳过），返回实际新增数量。
func (l *Library) AppendListItems(key string, tracks []model.Track) (int, error) {
	if _, ok := l.GetList(key); !ok {
		return 0, errors.New("歌单不存在")
	}
	existing := map[string]bool{}
	maxPos := -1
	rows, err := l.db.Query(`SELECT pos, track_key FROM list_items WHERE list_key = ? ORDER BY pos`, key)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var pos int
		var tk string
		if rows.Scan(&pos, &tk) == nil {
			existing[tk] = true
			if pos > maxPos {
				maxPos = pos
			}
		}
	}
	rows.Close()
	var add []model.Track
	for _, t := range tracks {
		if t.Key == "" || existing[t.Key] {
			continue
		}
		existing[t.Key] = true
		add = append(add, t)
	}
	if len(add) == 0 {
		return 0, nil
	}
	tx, err := l.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := upsertTracksTx(tx, add); err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT INTO list_items (list_key, pos, track_key) VALUES (?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	cover := ""
	for i, t := range add {
		if _, err := stmt.Exec(key, maxPos+1+i, t.Key); err != nil {
			return 0, err
		}
		if cover == "" && t.Cover != "" {
			cover = t.Cover
		}
	}
	if cover != "" {
		_, err = tx.Exec(`UPDATE lists SET updated_at = ?, cover = CASE WHEN cover = '' THEN ? ELSE cover END WHERE key = ?`, now, cover, key)
	} else {
		_, err = tx.Exec(`UPDATE lists SET updated_at = ? WHERE key = ?`, now, key)
	}
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(add), nil
}

// RemoveListItem 从列表中移除一首歌，并保持剩余条目顺序紧凑。
func (l *Library) RemoveListItem(key, trackKey string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT track_key FROM list_items WHERE list_key = ? ORDER BY pos`, key)
	if err != nil {
		return err
	}
	var keep []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil && k != trackKey {
			keep = append(keep, k)
		}
	}
	rows.Close()
	if _, err := tx.Exec(`DELETE FROM list_items WHERE list_key = ?`, key); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO list_items (list_key, pos, track_key) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	for i, k := range keep {
		if _, err := stmt.Exec(key, i, k); err != nil {
			stmt.Close()
			return err
		}
	}
	stmt.Close()
	if _, err := tx.Exec(`UPDATE lists SET updated_at = ? WHERE key = ?`, time.Now().UnixMilli(), key); err != nil {
		return err
	}
	return tx.Commit()
}

// replaceListItemsTx 在给定事务里整体重写列表条目（条目为曲目快照，先 upsert 进曲库）。
func replaceListItemsTx(tx *sql.Tx, listKey string, tracks []model.Track) error {
	if err := upsertTracksTx(tx, tracks); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM list_items WHERE list_key = ?`, listKey); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO list_items (list_key, pos, track_key) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	seen := map[string]bool{}
	pos := 0
	for _, t := range tracks {
		if t.Key == "" || seen[t.Key] {
			continue
		}
		seen[t.Key] = true
		if _, err := stmt.Exec(listKey, pos, t.Key); err != nil {
			return err
		}
		pos++
	}
	return nil
}
