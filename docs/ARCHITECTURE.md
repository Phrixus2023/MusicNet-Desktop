# MusicNet Desktop 架构说明

## 1. 总览

```
┌───────────────────────────── musicnet.exe (Wails v2) ─────────────────────────────┐
│                                                                                    │
│  WebView2 窗口                                                                      │
│  └─ frontend/dist（纯静态 SPA：搜索 / 收藏 / 历史 / 节点 + 底部播放条）              │
│        │ fetch('/api/...')                                                         │
│  Wails AssetServer：先找内嵌 frontend/dist，未命中交给 Server.Handler              │
│        │                                                                           │
│  internal/server  本地 HTTP API + prepare 任务状态机                                │
│        │                                                                           │
│  internal/core    启动装配                                                          │
│   ├─ internal/config    settings.json                                              │
│   ├─ internal/source    music-lib（主） + GD 音乐台（备用）                         │
│   ├─ internal/library   SQLite：曲目快照 / 收藏 / 歌单 / 历史 / 曲目→缓存映射       │
│   ├─ internal/cache     内容寻址缓存（share/catalog.json + share/audio/<hash>.pN）  │
│   └─ internal/p2p       进程内 Yao 节点（yaocore：node + dht + chunk + mdns）       │
│                                 │ UDP（加密握手会话）                               │
└─────────────────────────────────┼──────────────────────────────────────────────────┘
                                  ▼
                       其他 MusicNet / Yao 节点（P2P）
```

headless 模式（`-headless`）复用同一套 core / server，只是把 `Server.Handler` 挂到普通 `net/http.Server` 上再配一个静态文件目录，用于双实例联调与自动化验证。

## 2. 模块职责

| 包 | 职责 | 关键点 |
| --- | --- | --- |
| `internal/model` | 数据模型 | `Track{Key,Source,ID,Name,Artist,Album,Duration,Cover,Ext,Bitrate,Size,Link,Raw,Favorite,Cached}`；key 规则 `TrackKey="<source>:<id>"`、`PlaylistKey="<source>:pl:<id>"` |
| `internal/config` | 设置持久化 | `Settings{Quality,Platform,P2PEnabled,Seeding,GDAPI}`，原子写 `settings.json` |
| `internal/source` | 音源抽象 | 每个平台用三个 `music-lib` provider 分别满足 `Search` / `GetDownloadURL[WithQuality]` / `SearchPlaylist+GetPlaylistSongs` 小接口；`ResolveURL` 按 `lossless→high→standard` 逐档尝试，网易云失败再走 GD 同 ID 兜底 |
| `internal/library` | 本地曲库 | `modernc.org/sqlite`（WAL、`SetMaxOpenConns(1)`）；单连接下所有事务必须共用同一个 `tx`（`upsertTracksTx`），否则会自锁 |
| `internal/cache` | 内容寻址缓存 | 见 §4 |
| `internal/p2p` | Yao 接入 | 见 §5 |
| `internal/server` | HTTP API 与任务 | `prepare` 异步任务（`jobs.go`），前端 220ms 轮询任务状态 |
| `internal/core` | 装配 | settings → identity → cache → library → source → p2p（失败降级为 nil，仅日志）→ server |

## 3. 播放解析流程（prepare 任务）

`POST /api/prepare {key, quality?}` 创建任务后立即返回 `jobId`，后台 goroutine 按以下优先级解析：

```
1. 本地缓存   Cache.Available(key) 命中 → origin=cache
2. P2P        若 settings.P2PEnabled 且 P2P!=nil：
                P2P.FetchTrack(key)
                  ├─ p2p_catalog：遍历在线节点，拉取/刷新其曲库索引（20 秒内缓存）
                  ├─ 有节点拥有 → p2p_fetch：逐段逐块取回并校验（进度 12%→78%）
                  └─ 成功 → Cache.Add 落盘（p2p_save 86%）→ SetTrackCache → PublishAsync（leech→seed）
                     origin=p2p，记录 peer / peer_name
3. 在线音源   Src.ResolveURL(track, quality) → 下载（单曲上限 160MB）
                → SniffExt 识别后缀 → Cache.Add → SetTrackCache → PublishAsync
                origin=online
```

任务字段：`state(running|done|error)`、`phase`、`progress`、`origin`、`peer`、`peer_name`、`hash`、`ext`、`note`、`error`。
完成后前端把 `<audio>.src` 指向 `/api/audio/<hash>`（`http.ServeContent` 支持 Range 拖动），并调用 `POST /api/history`。

## 4. 本地缓存（内容寻址）

- 目录：`<data>/share/catalog.json` + `<data>/share/audio/<整曲 sha256>.p0..pN`
- 分段：`PartSize = 16MB`，单曲上限 `160MB`、最多 12 段；每段记录自己的 SHA-256（`Part.Hash`）
- `Cache.Add(data, meta)`：计算整曲 SHA-256 → 按 16MB 分段原子写盘 → 更新 `catalog.json`（原子 rename）→ 返回 `Meta`
- `Cache.OpenAudio(hash)`：跨分段的可 `Seek` 读取器，支撑 Range 播放
- 同一音频哈希在不同曲目键之间复用同一份文件；重复添加相同内容保留原 `AddedAt`
- `catalog.json` 损坏时备份为 `.bad` 并重建（音频分段仍可被重新 `Add` 复用）

## 5. P2P 层（Yao 网络）

### 5.1 身份与发现

- 身份：首次启动生成 Ed25519 / X25519 / NodeID，存 `<data>/p2p/identity.json`
- 见面卡：`meeting.Card` → `YAO1:...` 文本，写 `<data>/p2p/card.txt`，包含本机局域网 IPv4 + 127.0.0.1 的 `udp/<ip>:<port>`
- 局域网：`mdns.AnnounceID(selfID, cardText, 20s)` 广播 + 每 15 秒 `mdns.Browse(1200ms)` 发现 → 验签 → 建立会话（与 yaod / yaoapp 互通）
- 跨网络：手动粘贴见面卡 `AddPeerCard`（`meeting.DecodeCard` + `Verify`，拒绝本机卡）；对端持久化在 `p2p/peers.json`
- 保活：每 20 秒检查，会话 alive 发 `dht.Ping`，否则重新 `node.Dial`
- DHT 桥：`dht.NewBridge(selfID, nodeSender, table, store)`；`session_open` / `message` 事件分别喂给 `br.Learn` 与 `br.HandleMessage`；本地 `dht.Store` 上限调到 131072 条 / 512MB

### 5.2 为什么不用 Yao 的 workspace 目录共享

最初方案是把整个 `share/` 目录作为 `workspace:<nodeID>` 共享目录发布（`workspace.ScanFolder` + `workspace.Publish`）。实测发现 Yao workspace 带**开放格式白名单执法闸**（`workspace.CheckOpenFormat`）：只允许文本类与可预览图片，且单文件 ≤ 8MB，`ScanFolder` 遇到二进制音频文件会直接报错拒绝，无法把 mp3/flac 纳入清单。

因此 MusicNet 改为**直接使用更底层的 `chunk` 内容寻址层**发布二进制，并自定义了一个很小的目录指针键。

### 5.3 键设计（DHT）

| 键 | 值 | 说明 |
| --- | --- | --- |
| `musicnet:catalog:<nodeID>` | JSON `catalogPointer{node, hash, size, updated_at}` | 小指针，指向内容寻址的 `catalog.json`（总是 `Publish` 到本地 store 并复制到最近 3 个节点） |
| `file:<文件 sha256>` | `chunk.Manifest` JSON（含块哈希列表，本节点 Ed25519 签名） | 清单：`catalog.json` 本体和每个音频分段各一份 |
| `chunk:<块 sha256>` | 32KB 块原始字节 | `chunk.Split` / `chunk.Publish` 生成 |

说明：Yao DHT 传输层单值预算约 44KB（`protocol.MaxRPCValue`），32KB 块 base64 后仍在一帧内；分段取 16MB 是为了让一份清单（512 块 ≈ 34KB）稳在预算内。

### 5.4 发布（做种）

`PublishNow()`（加锁串行；由 `PublishAsync` 去抖 600ms 触发，或每 25 分钟定时续期 TTL）：

1. 读 `share/catalog.json` 并解析（一致快照）
2. 逐个音频分段（按段哈希去重）：校验文件 SHA-256 → `chunk.Split` → 清单 `Sign(Ed25519Seed)` → `chunk.Publish`（每块 `chunk:<h>` + 清单 `file:<h>`，TTL 2 小时）
3. 发布 `catalog.json` 本体（同上）
4. 发布目录指针 `musicnet:catalog:<nodeID>`

顺序保证：其他节点看到新目录指针时，目录里列出的音频分段一定已经发布。只在前 3 步都发布完后才更新指针；某一段失败只记告警不阻塞其余内容。

触发时机：启动、`Cache.Add` 之后（新缓存或 P2P 取回）、设置里重新打开做种、手动「立即刷新发布」、25 分钟定时续期。

### 5.5 曲目索引与取回

- `fetchCatalog(peerID, force)`：会话非 alive 先 `Dial` → 直问对端 `FindValue musicnet:catalog:<peerID>`（对端明确回"没有"则直接判定「节点尚未发布曲库」，不再做全网迭代查找）→ 解析指针并校验 `node == peerID`、hash/size 合法 → `chunk.FetchManifest(file:<hash>)` 并校验 `Pub == peerID` 且 Ed25519 签名有效 → `chunk.AssembleBlocks` 逐块校验并拼装 → 要求 `Catalog.Node == peerID` → 缓存 20 秒
- `FindProviders(key)`：遍历会话 alive/stale 的节点，刷新目录（20 秒内复用），返回 `cat.Tracks[key]` 且通过 `validMeta`（64 位 hex 哈希、分配合计 == Size、段 ≤ 16MB、路径 `audio/<hash>.p{i}`）的提供者
- `FetchTrack(key)`：无提供者返回 `(nil, nil)`（转在线音源）；否则对每个提供者尝试 `fetchMetaFromPeer`：
  1. 先取回并验证每段的 chunk 清单（签名者必须是该节点，`FileID/Size` 与目录一致）
  2. 逐块 `Fetch(chunk:<h>)` → 校验块大小、累计长度、块 SHA-256（进度回调 `p2p_fetch done/total 块`）
  3. 校验整段长度与 SHA-256 → 拼接所有段 → 校验整曲长度与 SHA-256
- 取回成功即 `Cache.Add` 落盘、`SetTrackCache`、`PublishAsync` 加入做种（leech → seed）

### 5.6 数据完整性链

```
目录指针(node/hash/size) ──绑定── peerID
        │
catalog.json ── SHA-256 = 指针 hash ── chunk 清单 file:<hash> ── 签名者 = peerID（Ed25519）
        │
分段 Part{Hash,Size} ── chunk 清单签名者 = peerID ── 逐块 SHA-256 ── 整段 SHA-256 = Part.Hash
        │
整曲 Meta.Hash = SHA-256(拼接所有段)
```

任何一层被篡改或损坏都会在落盘前被拒绝。目录指针与 `Catalog.Node` 的归属校验只防止「别的节点顶替目录」；关键的内容真实性由上述 SHA-256 哈希承诺 + 清单签名保证。

### 5.7 吞吐与限制

- Yao `NodeBridge` 出站限速 20 RPC/秒（突发 20）、入站 30/秒：4.4MB 歌曲 ≈ 130 个 32KB 块，同机双实例实测取回约 6 秒（先约 7 秒发布完）
- 本地 `dht.Store` 是内存态（上限 131072 条 / 512MB，按 TTL 过期）：进程重启后由启动时的发布重新填充；共享音频本体从磁盘按需读取 32KB 块，不整段常驻 DHT 内存
- 缓存自动淘汰：`cache.Meta.LastAccessAt` 记录最近访问时间；超限时按 LRU 淘汰未被保护的内容，保护集合来自 `library.ProtectedTrackKeys()`（收藏歌曲、我的歌单曲目、收藏 / 离线歌单曲目、最近 50 条历史）与读取期 `PinHash`；`Cache.Counters()` 记录播放准备阶段的命中 / 未命中与淘汰次数 / 释放字节
- 离线歌单：SQLite 表 `offline_playlists(playlist_key, kind, created_at)` 持久化离线标记；`internal/server/offline.go` 后台串行调用准备流程，逐首写入缓存并汇报阶段，失败曲目不再重试直到用户触发重试；离线曲目自动进入缓存保护集合
- 节点健康诊断：`GET /api/p2p/health` 汇总 P2P 状态（发现 / STUN / 中继 / 发布 / 做种）、`p2p/contrib.json` 的当日上传统计、服务端当日下载统计（区分 P2P / 在线）、缓存统计与离线任务状态，输出检查项列表与整体结论；`GET /api/offline/status`、`POST /api/offline/toggle`、`POST /api/offline/control` 提供离线歌单管理
- 节点页可设置做种上传限速（KB/s）与做种时段（默认关闭，全天做种；开启后支持跨午夜，时段外不增加流量积分）；做种关闭或不在时段内时，`handleLocalAudioFindValue` 直接不响应音频块请求，由对端回退其它节点 / 在线音源；限速通过异步 worker 预约发送时间实现，不阻塞节点事件循环
- 做种白名单：SQLite 表 `seed_whitelist_playlists(playlist_key, kind, created_at)` 记录白名单歌单；`GET /api/seed-whitelist`、`POST /api/seed-whitelist/toggle` 管理白名单，服务端汇总白名单歌单曲目对应的缓存哈希（可选追加 `Cache.LocalHashes()`）下发给 `P2P.SetSeedWhitelist`；音频块读取入口按白名单校验，目录发布按允许哈希过滤曲目
- P2P 增量发布：`PublishNow` 复用 `publishedParts` 中未超过 75 分钟的音频分段索引，只对新增或变更的音频分段做读盘与分块清单发布；白名单过滤后未允许的分段不再提供访问
- 音频指纹：`internal/fingerprint` 调用外部 ffmpeg 解码前 24 秒为 8kHz 单声道 PCM，计算 64 帧对数 RMS 归一化指纹（`e1` + hex），相似判断允许 ±2 帧偏移且相关系数 ≥ 0.90；准备阶段下载完成后若本机已有指纹且命中，缓存通过 `AddAlias` 登记同曲别名复用已有分段；未安装 ffmpeg 静默跳过；今日贡献统计另记录 `today_peer_ids` 以得出今日服务节点数。节点页可见性：`cache.FingerprintGroups()` 按指纹分组给出同曲不同源条目，`cache.UnfingerprintedHashes()` 列出待补算；`GET /api/fingerprint` 返回可用性、已生成数与分组，`POST /api/fingerprint/scan` 启动后台低优先级逐首补算，状态通过 `fingerprintScanState` 汇报
- P2P 续传与选源：`internal/p2p/partial.go` 以块内容 SHA-256 将已校验分块原子写入 `<dir>/partial/<hash[:2]>/<hash>`，下载前优先命中并校验复用，整曲成功后清理、启动时清理 7 天前文件；`peerPerf` 记录每个节点的 RTT、成功/失败次数与最近成功时间，`peerScore` 在原有 LAN/online 排序基础上优先更快更稳节点；无在线节点时 `FindProviders` / `FindCrossSourceProviders` 直接返回空，避免空等发现索引
- 宿主稳定性：`internal/hostcore/launch.go` 启动等待上限 35 秒并 100ms 轮询，侧车进程提前退出时立即返回并附 `launch.log` 尾部，指定端口连续失败后追加一次随机端口尝试；`LastHostError()` 由健康诊断展示并在成功启动/探测后清空
- 播放增强：前端 `localStorage` 保存 `musicnet.playerState.v1`（播放队列/当前曲目）与 `musicnet.positions.v1`（逐曲续播进度）；自动切歌不继承旧进度，支持 3/5 秒淡入淡出、剩余 16 秒内预热下一首、`DynamicsCompressorNode` 响度均衡、迷你/桌面歌词模式（桌面桥 `DesktopBridge.SetMiniMode` 切换置顶紧凑窗口）以及 `navigator.mediaSession` 媒体键控制
- 内存回收：`internal/server/runtime.go` 的 `maybeTrimMemory()` 在 RSS ≥ 1500MB 且距上次回收 ≥ 5 分钟时调用 `debug.FreeOSMemory()`；`POST /api/runtime/trim` 提供手动触发，运行状态卡片和健康诊断展示对应信息
- 设备同步补全：`library.SyncState` 新增 `history`（每曲取较新 `played_at`，最多 500 条），`library.ClearHistory` 写入 `history/all` 墓碑并随同步传播；`Settings.UIStyle` 同步界面主题，前端切换主题时写回 `PUT /api/settings` 并在启动 / 轮询时跟随服务端设置
- 缓存达到容量上限时按 LRU 自动淘汰非保护音频（同一哈希的别名作为一组整体删除）；收藏歌曲、收藏 / 我的歌单曲目、最近 50 条播放历史通过 `Library.ProtectedTrackKeys` 注入保护集合，正在播放的音频另由 `PinHash` 保护
- 每 25 分钟全量重发一次内容以续期 TTL（块键内容寻址不变，本地 store 只覆盖不重复占内存）

## 6. 前端

纯静态三件套（无构建步骤）：

- `frontend/dist/index.html`：侧栏（搜索 / 收藏 / 历史 / 节点 + 缓存与在线节点统计）、主视图容器、底部播放条、`<audio>`
- `frontend/dist/style.css`：深色主题，统一圆角 / 间距 / 悬停底色
- `frontend/dist/app.js`：单一状态对象 `S` + 模板函数渲染视图 + 事件委托
  - 视图：search（平台 chips / 单曲·歌单 tab）、playlist（歌单详情）、favorites（歌曲/歌单）、history、p2p（本机节点 / 见面卡 / 添加节点 / 在线节点）
  - 播放：点击列表行 → `POST /api/prepare` → 轮询 → 设置 `audio.src` → 播放 → 写历史；播放中列表行显示均衡器动画
  - 徽标：`本地缓存`（绿）/ `P2P · 节点名`（蓝）/ `在线音源`（黄）
  - 每 6 秒刷新 `/api/status` 与 `/api/p2p/status` 更新侧栏与节点页（节点页输入框聚焦时不重绘，避免打断输入）

## 7. 验证记录（2026-12-21）

环境：Windows，Go 1.27.4，`CGO_ENABLED=0`。同机双 headless 实例（NodeA `:17861/udp 41311`，NodeB `:17862/udp 41312`），全新数据目录。

| 步骤 | 结果 |
| --- | --- |
| `go vet ./...`、headless 与桌面版编译 | 通过 |
| 双实例 mDNS 自动发现 | 通过（B 看到 NodeA，`session=alive`） |
| A 搜索「晴天 周杰伦」→ prepare | `origin=online`，mp3 4.3MB 落 `share/audio/<hash>.p0`，`catalog.json` 写入 |
| A 发布 | 日志 `已发布曲目索引 + 1 个音频分段`（2 个对象），无告警 |
| B `POST /api/p2p/peers/{A}/refresh` | 返回 `tracks=1`（目录指针 + chunk 清单验签 + 逐块校验通过） |
| B prepare 同一首 | `origin=p2p`、`peer=NodeA`、`peer_name=NodeA`，6 秒完成，本地文件 SHA-256 与 A 完全一致 |
| B 落盘后自动做种 | B `published_files=2`，无告警 |
| A 再 prepare 同一首 | `origin=cache` |
| `GET /api/audio/<hash>` Range | `206`，`Content-Range: bytes 1000-2000/4497645`，`audio/mpeg` |
| 播放历史 / 收藏歌曲 / 收藏歌单 / 歌单详情 | 均正常（歌单首次拉取遇到一次空列表，已增加重试一次） |
| 设置 PUT（seeding / p2p_enabled / quality / platform） | 生效并持久化 |
| 手动添加节点（粘贴见面卡）/ 非法卡拒绝 / 立即发布 | 正常 |
| headless 静态资源（`/`、`/app.js`、`/style.css`） | 200 |
| 桌面版 `musicnet.exe` 启动 | 进程存活，日志含 `[WebView2] Environment created successfully` |

## 8. 后续路线

- DHT store 磁盘持久化（`Store.SaveFile/LoadFile`）、做种白名单与限速、缓存删除与容量上限
- 分块并发取回、多提供者并行取回；对已知节点优先直连、按剩余带宽选源
- 歌词、歌单本地创建与编辑、队列播放顺序（随机 / 单曲循环）
- 设置页 UI 化 GD 音乐台地址；多源聚合搜索
- 把「曲目索引」做成可验证的增量更新（只发布变化的段与条目）