// Package model 定义跨层共享的音乐领域类型。
package model

import "strings"

// Track 是一首歌曲的统一表示（搜索结果、收藏、历史都存这一份快照）。
type Track struct {
	Key      string `json:"key"` // 全局唯一键：<platform>:<id>，例如 netease:1234567
	Source   string `json:"source"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Duration int    `json:"duration"` // 秒
	Cover    string `json:"cover"`
	Ext      string `json:"ext,omitempty"`
	Bitrate  int    `json:"bitrate,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Link     string `json:"link,omitempty"`

	// Raw 是音源解析播放地址所需的内部快照（music-lib 的 model.Song JSON 或 GD 描述符），不下发给前端。
	Raw string `json:"-"`

	Favorite bool `json:"favorite"`
	Cached   bool `json:"cached"`
}

// Playlist 是歌单的统一表示。
type Playlist struct {
	Key         string `json:"key"` // <platform>:pl:<id>
	Source      string `json:"source"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Cover       string `json:"cover"`
	TrackCount  int    `json:"track_count"`
	Creator     string `json:"creator,omitempty"`
	Description string `json:"description,omitempty"`

	Raw      string `json:"-"`
	Kind     string `json:"kind,omitempty"` // "album" 表示专辑；空或 "playlist" 表示歌单
	Favorite bool   `json:"favorite"`
}

// HistoryEntry 是一条播放历史。
type HistoryEntry struct {
	Track    Track `json:"track"`
	PlayedAt int64 `json:"played_at"`
}

// LocalList 是用户在本机创建的歌单（列表）。歌单条目是本地曲库里的曲目快照，
// 可以由用户逐首添加，也可以把某个在线歌单整体收藏为一个列表。
type LocalList struct {
	Key         string `json:"key"` // local:<id>
	Name        string `json:"name"`
	Cover       string `json:"cover,omitempty"`
	TrackCount  int    `json:"track_count"`
	SourceKey   string `json:"source_key,omitempty"` // 来自哪个在线歌单（本地新建为空）
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// TrackKey 生成歌曲键。
func TrackKey(source, id string) string { return source + ":" + id }

// PlaylistKey 生成歌单键。
func PlaylistKey(source, id string) string { return source + ":pl:" + id }

// AlbumKey 生成专辑键（与歌单共用快照表，用 :al: 区分）。
func AlbumKey(source, id string) string { return source + ":al:" + id }

// KindOf 按键名判断是专辑还是歌单。
func KindOf(key string) string {
	if strings.Contains(key, ":al:") {
		return "album"
	}
	return "playlist"
}

// ParseKey 把键拆回 (source, 剩余部分)。
func ParseKey(key string) (source, id string) {
	if i := strings.Index(key, ":"); i > 0 {
		return key[:i], key[i+1:]
	}
	return "", key
}