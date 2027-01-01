# MusicNet Desktop

本地优先的桌面音乐播放器：搜索、播放、收藏歌曲与歌单、播放历史一应俱全；不同的是——**播放过的在线音乐会按内容哈希缓存到本地，并借助 Yao 网络（yaocore）把缓存分享给其他在线节点：能发现对方时优先从对方缓存里取歌（P2P），让每个在线用户都成为宏观音乐库的一部分。**

- 桌面壳：Go 本地服务 + 共享静态 Web 前端 + 系统浏览器 PWA 独立窗口（无内嵌 WebView，前端内嵌进单个 exe）
- 音源：`music-lib` 为主（网易云 / QQ / 酷狗 / 酷我 / 咪咕 / JOOX / 哔哩哔哩），GD 音乐台为网易云备用；海外补充源：Audius、Internet Archive
- 本地库：SQLite（`modernc.org/sqlite`，纯 Go 无 CGO）
- 缓存：内容寻址（SHA-256），每段 ≤ 16MB
- P2P：进程内嵌入 `yaocore`（Yao-Core 的 node / dht / chunk / mdns 等包）

## 界面预览

![MusicNet Desktop 歌单与封面](docs/screenshots/lists.png)

| 共享歌单（在线歌单 / 网络热门曲目） | 单曲播放（歌词 / 评论 / 音效） |
| --- | --- |
| ![共享歌单](docs/screenshots/shared-playlists.png) | ![单曲播放](docs/screenshots/now-playing.png) |

| 歌单详情 | 关于与多语言 |
| --- | --- |
| ![歌单详情](docs/screenshots/playlist-detail.png) | ![关于](docs/screenshots/about.png) |

![P2P 更新](docs/screenshots/p2p-update.png)

## 功能

| 模块 | 说明 |
| --- | --- |
| 搜索 | 多平台切换；单曲 / 歌单两种结果；点击即播 |
| 播放 | 底部播放条（上一首 / 播放暂停 / 下一首 / 进度拖动 / 音量 / 静音）；队列跟随所在歌单；播放全部或连续播放时遇到音源失效 / 无法解析的歌曲会自动跳到下一首（连续整张歌单都失败时停止并提示，避免死循环） |
| 播放解析优先级 | 本地缓存（含本机其它音源的同曲复用）→ 在线节点 P2P 取回（同曲目键精确匹配优先，未命中则跨源同曲匹配）→ 在线音源下载（所选音源解析地址或下载失败时，自动到其它平台按「歌名+歌手 → 纯歌手 → 同名专辑逐曲」多级查找同一录音重试，兼容 JOOX 罗马音歌名与简繁署名差异），下载后落本地缓存并回填做种；未缓存的 P2P 取回与在线下载支持边下边播，首批音频到达即开始播放 |
| 收藏 | 收藏 / 取消收藏歌曲与歌单，收藏页分「歌曲 / 歌单」 |
| 播放历史 | 自动记录（同一首 60 秒内去重，保留最近 500 条），可一键清空 |
| 缓存共享 | 节点页展示本机 node_id、见面卡、在线节点、缓存数、最近发布时间；可开关「做种」与「P2P 优先取歌」、设置做种上传限速与做种时段（默认关闭、全天做种；开启后时段外暂停音频上传且不增加流量积分，跨午夜时段自动识别）、切换首选音质、手动添加 / 移除 / 刷新节点目录、立即重新发布；发布共享时登记布隆摘要索引，找歌先筛候选节点、多节点时并行 32KB 分块取回并逐块校验 |
| 运行状态与设备同步 | 节点页展示运行时长、CPU / 内存 / 协程 / 缓存与日志、更新包占用，可复制或导出已脱敏诊断信息；开启设备同步并填写相同同步码后，同网自有设备自动加密同步收藏歌曲、收藏歌单、我的歌单与可同步设置（含删除墓碑）；日志达到 16 MB 自动轮转保留 3 份，发布新版后自动清理旧安装包 |
| 缓存目录与本地曲库 | 节点页「缓存目录与本地曲库」分为两部分：① **下载缓存目录**（必需）：保存从在线音源下载的托管缓存，可设为任意本机文件夹、移动硬盘或 NAS 挂载路径，切换时自动把已下载缓存复制到新目录，不移动 / 删除原有文件；② **本地曲库文件夹**（可添加多个）：用户自行添加本机硬盘、移动硬盘或 NAS 上的音乐文件夹，程序自动扫描其中的 MP3 / FLAC / M4A / AAC / OGG / OPUS / WAV（读取内嵌标签，缺失时按「歌手 - 歌名」文件名回退），直接登记并共享到 Yao 网络，不复制原文件；每个路径可单独移除（只移出索引、不删原文件），路径暂时不可用（如 NAS 未挂载）时保留原索引；支持重新扫描、恢复默认缓存目录，重启后沿用设置并在启动时后台扫描 |
| 我的贡献 | 节点页「我的贡献」记录本机共享的音乐（托管缓存或本地曲库文件）被其他节点通过 Yao 网络取用的明细：对方节点、曲目、来源类型、提供流量与获得积分；按「每提供 1 MB 流量计 1 积分（不足 1 MB 按 1 分计）」累计，持久化到 `p2p\contrib.json` |
| 单曲 P2P 热度 | 「共享歌单 → 网络热门曲目」与搜索结果徽标展示近 7 天在线节点通过 P2P 取歌的近似热度：本机按曲目累计独立取用节点与有效节点日（同一节点对同一首歌每天只计 1 次，并用 7 天位图跨缓存节点按位去重），统计小文档发布到 DHT 键 `musicnet:heat:<nodeID>`，查询时并发汇总在线节点；热度分 = 独立节点数 × 100 + 有效节点日 × 10，持久化到 `p2p\heat.json` |
| 网络正在听 | 「共享歌单 → 正在听」汇总其他在线节点当前播放的歌曲：节点播放时把歌名 / 歌手 / 专辑 / 时长 / 封面发布到 DHT 键 `musicnet:now:<nodeID>`（2 分钟过期、25 秒续期，暂停 / 停止 / 关闭共享立即写入撤销墓碑），不发布本地路径或音源信息；支持左键搜索并播放该歌曲，右键「进入该节点的共享歌单」按节点筛选共享歌单；节点页可开关「共享正在听」 |
| 缓存容量上限 | 节点页「下载缓存目录」里可设置缓存容量上限（GB，0 或留空 = 不限，默认不限）：达到上限后自动按最近访问时间（LRU）清理非收藏歌曲、非收藏歌单曲目、非最近 50 条播放历史的缓存，为新媒体腾出空间；离线歌单曲目、我的歌单曲目、正在播放或正在读取的内容不会被自动删除，全部受保护导致无法腾挪时会给出中文提示；调低上限时也会立即按新上限清理；本地曲库文件夹不占用该额度 |
| 离线歌单 | 歌单详情与我的歌单均可点「离线保存」：后台串行把缺失曲目逐首取回并缓存，歌单页顶部显示整体进度与当前歌曲阶段，支持暂停 / 继续 / 重试失败歌曲，应用重启后自动续传；离线歌单曲目纳入缓存保护，不会被 LRU 自动清理，取消离线保存后恢复普通缓存。 |
| 节点健康诊断 | 节点页「健康诊断」卡片汇总 P2P 节点、公网发现、NAT / 公网映射、中继通道、在线节点、目录发布、做种与积分、缓存与离线、今日流量，自动给出「正常 / 有提示 / 需处理」结论和一键重新检查；今日做种上传统计跨天清零并落盘，下载量按 P2P / 在线来源区分，并显示今日上传量 / 积分 / 服务节点数。 |
| 做种白名单与增量发布 | 节点页可开启「仅共享白名单歌单」（可选包含本地曲库），在歌单详情点「允许做种」把歌单加入白名单，其余缓存不会上传；P2P 目录发布跳过 75 分钟内已发布且未变更的音频分段，只重发新增或变更部分。 |
| 跨源音频指纹 | 安装 ffmpeg 时在后台为已缓存音频提取 64 帧能量指纹；跨源取回同一录音时优先识别并复用本机已有音频（登记别名，不重复占用缓存）；未安装 ffmpeg 自动跳过，不影响播放。 |
| 设备同步补全 | 设备同步除收藏、歌单和设置外，还同步播放历史（同曲取较新时间，清空历史通过墓碑同步到其他设备）与界面主题；界面主题在任一设备切换后可通过同步码带到其他设备。 |
| 歌手主页 | 曲目右键菜单「歌手主页」自动从 MusicBrainz（官网 / 博客 / Bandcamp / 社交平台 / 视频频道）与网易云音乐歌手页解析主页链接，并按歌手缓存在本地 `artist_links.json`；弹窗内点击用系统默认浏览器打开（仅允许 http/https），也支持手动绑定博客 / 抖音 / 微博 / B站 / 官网等主页链接并保存在本机（按域名自动识别平台标签）；「共享歌单 → 正在听」右键同样可用 |
| 作者动态 | 曲目右键菜单「作者动态」汇总该歌手近期全网资讯（优先百度资讯搜索，抓取失败或没有近期相关结果时回退 360 资讯搜索，按歌手名/娱乐语境过滤分词误匹配与同名不同人，演出只按标题匹配并跳过场馆名误匹配；百度资讯触发安全验证后暂停该源 10 分钟避免连续风控）与近期发行作品（网易云音乐歌手专辑 / 单曲），弹窗内显示封面、发布时间、来源与摘要，点击条目用系统默认浏览器打开原文；数据缓存在本地 `artist_activity.json`（30 分钟，部分来源失败时 8 分钟，可手动刷新），「共享歌单 → 正在听」右键同样可用 |
| 动态 | 与「搜索」页合并：搜索框为空时自动汇总「收藏歌曲 / 我的歌单 / 收藏的歌单」中所有歌手的近期全网资讯与网易云近期作品（输入关键词后展示搜索单曲 / 歌单结果，清空即回到动态），按时间倒序展示，支持「全部 / 资讯 / 作品」筛选、分页显示更多、手动强制刷新；点击歌手可打开作者动态弹窗，点击条目用系统默认浏览器打开原文，同一歌手只按主歌手去重；支持流式按条更新（先展示本机缓存快照，再合并在线节点共享动态并逐位歌手推送新抓取结果；后台先对比新旧资讯 / 作品内容，没有新增或变化时不向前端推送）；程序启动约 3 秒后及每 10 分钟在后台自动预热（收藏 / 歌单变化后约 3 秒也会触发），并在后台与在线节点互通各自收藏相关的动态缓存快照（签名校验、按歌手名合并去重） |
| 共享歌单 | 侧栏「共享歌单」页汇总所有在线节点公开的「我的歌单」，支持按歌单名 / 节点名 / 歌单内歌曲搜索、分页浏览、直接播放与一键导入到我的歌单；本机歌单的新建、重命名、增删歌曲、删除都会自动重新发布到 Yao 网络 |
| 电台 | 侧栏「电台」页内置约 100 个国内广播直播（央广 14 路、CRI、上海 / 北京 / 广东 / 江苏 / 浙江 / 山东 / 四川 / 东北 / 新疆等地方台及网络音乐台，共 30 个广播源）；支持关键词与类型 / 广播源筛选，点击电台直接收听，支持暂停 / 继续、底栏「直播」状态、单曲播放页电台信息与自动重连；MP3 / AAC 直连流与 HLS 流（内置 hls.js）均由本地服务代理并自动回退线路 |
| 节点发现 | 同一局域网 mDNS 自动发现（与 yaod / yaoapp 共用 `_yao._udp.local`）；跨网络默认使用内置公网发现服务器（轻量 HTTP 登记 + STUN 公网 UDP 映射 + 定时拉取在线节点），也可改填自建服务器，并保留粘贴对方见面卡（`YAO1:...`）手动添加；取歌时同局域网在线节点优先于公网节点 |
| 多语言与关于 | 支持简体中文 / English / 日本語 / 한국어 / Русский / Español；侧栏「关于」页展示版本号、运行平台、Go / SQLite 版本与技术栈，版本信息里的 `docs/HELP.md` 与 `docs/RELEASE_NOTES.md` 可直接点击打开内置使用帮助和版本更新日志弹窗，页面下方附有版权声明（尊重著作权、支持正版音乐） |
| 界面风格 | 侧栏底部「界面风格」可在「经典深色」「透明玻璃」与「云白亮色」之间切换并自动记住选择：透明玻璃借鉴开源项目 fursonek/smooth 的玻璃岛设计，提供多团柔光色晕沿不规则闭合路径流动、叠加静止细颗粒噪波、亮色占比更高的流体噪波氛围背景（以蓝紫彩色搭配淡粉、淡薄荷与暖白，避免过于艳俗），首尾无缝循环，半透明毛玻璃侧栏 / 主内容 / 胶囊播放器、卡片与按钮的悬停抬升和按压回弹、点击涟漪，以及随播放状态律动的音波指示；云白亮色采用浅蓝雾面背景、白色磨砂岛式面板、深靛蓝选中态与主按钮、顶部边缘进度条和统一 24px 圆角；系统开启「减少动态效果」时自动降低动效 |
| 更新 | 新版本运行后自动把当前桌面安装包共享到 Yao 网络；安卓版共享包在后台静默同步：发现网络中有更新的安卓版就自动下载、校验并更新本机共享包（无需确认、不展示在更新页，也不影响桌面版检查更新，不扫描数据目录），从而多提供一个安卓更新源；桌面版与安卓版各只保留最新一份；「更新」页的检查更新与下载只针对桌面版，可从多个节点并行分块拉取、校验后合并，支持断点续传（保留 `.part` 与断点元数据，重试时逐块校验后只补缺失块）；安卓 APK 仅保存到本地供传到手机安装，不会安装到桌面版 |

## 快速开始

直接运行 `musicnet.exe` 即可（首次启动会在 `%APPDATA%\MusicNet` 创建数据目录，并启动本地服务打开播放器界面）。

首次启动时，如果还没有安装 PWA，桌面快捷方式会先用 Chrome/Edge 的独立应用窗口（`--app`）直接打开播放器，不会跳出带地址栏和标签页的浏览器；侧栏与关于页提供「安装桌面应用」按钮，点击后会打开普通浏览器安装窗口完成 PWA 安装。安装为 PWA 后，桌面快捷方式会自动唤起 PWA 独立窗口；首次打开如果仍显示系统标题栏，点击标题栏右上角的 `^` 一次即可隐藏系统标题栏，最小化 / 最大化 / 关闭按钮会直接浮在主界面右上角（之后会记住）。请从 MusicNet 快捷方式启动：程序会先启动本地服务，再自动唤起已安装的桌面应用；关闭应用窗口后本地服务会自动退出。

命令行参数（桌面版与 headless 版共用）：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-data <dir>` | `%APPDATA%\MusicNet`（或环境变量 `MUSICNET_DATA`） | 数据目录 |
| `-headless` | 关 | 不建窗口，只起本地 HTTP 服务（浏览器访问 / 双实例联调） |
| `-addr <host:port>` | `127.0.0.1:17860` | headless 监听地址 |
| `-web <dir>` | `frontend/dist` | headless 静态资源目录 |
| `-udp-port <n>` | `0`（随机） | Yao 节点 UDP 端口 |
| `-name <name>` | 主机名 | 节点显示名（写进见面卡） |
| `-no-mdns` | 关 | 关闭局域网 mDNS 自动发现 |
| `-discovery-url <url>` | 内置默认发现服务器（或环境变量 `MUSICNET_DISCOVERY_URL` / `settings.json` 的 `discovery_url`） | 公网节点发现服务器地址，如 `http://110.41.133.112:8787` |
| `-discovery-stun <host:port>` | 空（使用发现服务器下发的 STUN 地址） | 显式指定 STUN 服务器 |
| `-no-p2p` | 关 | 关闭 P2P 节点（退化为纯本地缓存播放器） |
| `-seed` | 关 | 公网种子模式：无窗口运行，并在同一进程内启动发现 HTTP 与 STUN 服务 |
| `-seed-listen <addr>` | `:8787` | 种子模式发现服务 HTTP 监听地址 |
| `-stun-listen <addr>` | `:3478` | 种子模式 STUN UDP 监听地址（留空关闭 STUN） |
| `-stun-advertise <host:port>` | 空（按请求 Host 推导） | 种子模式返回给客户端的 STUN 地址 |
| `-seed-relay` | 关 | 种子模式兼任 Yao 中继，与 STUN 共用 `-stun-listen` 的 UDP 端口，直连失败时转发端到端加密流量 |
| `-seed-relay-advertise <host:port>` | 空（沿用 `-stun-advertise` 或按请求 Host 推导） | 返回给客户端的中继地址 |
| `-seed-ttl <duration>` | `3m` | 种子模式节点登记过期时间 |
| `-seed-max-peers <n>` | `2000` | 种子模式最多保存的节点数 |

### 体验 P2P 共享

1. 两台电脑（或同一台电脑开两个实例）都启动 MusicNet，确保在同一局域网 → 节点页会自动出现对方。
2. 节点 A 搜索并播放一首歌 → 自动缓存到本地，约 1 秒后发布到 Yao 网络。
3. 节点 B 搜索并点击播放**同一首歌** → 播放条徽标显示 `P2P · 节点名`，日志出现 `命中 P2P 节点 <id>`，取回后落本地缓存并自动加入做种。
   - **共享歌单**：节点 A 在「歌单」里新建或修改「我的歌单」→ 自动发布歌单索引（独立于音频分段，约 1 秒内上线）；节点 B 打开侧栏「共享歌单」即可分页浏览、搜索所有在线节点公开的歌单，点开可播放全部、逐首播放或「导入到我的歌单」；对方歌单变动后自动更新。
   - **跨源同曲命中**：即使 B 用的是另一个音源的条目（如 A 缓存的是酷我版、B 点的是咪咕/QQ 版），精确曲目键未命中时会按「归一化歌名完全相同 + 至少一位歌手一致 + 时长差 ≤ 5 秒（专辑一致优先）」在对端目录里找同一录音，校验哈希后取回并登记到 B 当前曲目键下（弹窗「跨源命中同曲缓存」）。
   - **本机同曲复用**：本机已缓存其它音源的同曲时，再播放新音源的同曲会直接复用同一份音频文件（内容寻址去重），不再重新下载。
4. 跨网络时：默认使用内置公网发现服务器，无需填写；如需自建，可在节点页「公网发现服务器」改成自己的 `musicnet-discovery` 地址（或启动时加 `-discovery-url`），节点会自动登记并用 STUN 探测公网 UDP 地址；也可继续用「我的见面卡」手动发送给 B，B 粘贴到「添加节点」连接。

### 公网节点发现服务器

`musicnet -seed` 已把发现 HTTP 与 STUN 合并进主程序，公网只需运行一个 `musicnet` 进程（旧版 `cmd/musicnet-discovery` 仍保留以兼容旧部署）：

```bash
musicnet-linux-amd64 -seed -seed-relay -headless -no-mdns \
  -data /var/lib/musicnet -addr 127.0.0.1:17860 \
  -seed-listen :8787 -stun-listen :3478 -stun-advertise musicnet.example.com:3478 \
  -name musicnet-seed
```

`-seed-relay` 会让同一进程启动 Yao 中继节点并复用 STUN 的 UDP 端口（默认 `3478`），发现接口会下发中继地址与节点 ID；客户端跨 NAT 打洞/直连失败时自动回退中继。种子节点同时会以普通 MusicNet 节点登记到发现服务（固定公网地址写入见面卡），并把当前版本的 Setup 安装包共享到网络作为兜底更新源；如需由种子节点直接提供最新安卓版，可用环境变量 `MUSICNET_UPDATE_ANDROID=/path/to/MusicNet-Android-vX.apk` 显式指定（不扫描数据目录），其他节点发现最新版安卓包后会自动在后台下载并加入共享；每个平台只保留最新版。不加 `-seed-relay` 且加 `-no-p2p` 时，种子进程只提供发现与 STUN。

`cmd/musicnet-discovery` 仍保留为零依赖独立服务器：只保存节点签名见面卡与在线状态（默认 3 分钟过期），同时在同一进程提供 STUN UDP 监听，不保存音乐、不转发音频。

```powershell
# 构建服务器（Windows / Linux 均可交叉编译）
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags "-s -w" -o musicnet-discovery.exe .\cmd\musicnet-discovery
$env:GOOS = "linux"; $env:GOARCH = "amd64"
go build -trimpath -ldflags "-s -w" -o musicnet-discovery-linux-amd64 .\cmd\musicnet-discovery
```

在公网服务器上运行（放行 TCP 8787 与 UDP 3478）：

```bash
./musicnet-discovery-linux-amd64 -listen :8787 -stun-listen :3478 -stun-advertise musicnet.example.com:3478
```

客户端在节点页填写 `http://<服务器IP>:8787` 或 `https://musicnet.example.com`；若走 HTTPS 反向代理，务必用 `-stun-advertise` 指定外网可达的 STUN 地址。发现服务器只解决“找到对方 + 获得公网 UDP 映射”，对称 NAT / CGNAT 仍可能需要后续的 UDP 打洞或中继兜底。

同机双实例联调示例（PowerShell）：

```powershell
# 实例 A（桌面窗口）
.\musicnet.exe -data "$env:TEMP\mn-a" -udp-port 41311 -name NodeA
# 实例 B（headless，浏览器打开 http://127.0.0.1:17862）
.\musicnet-cli.exe -data "$env:TEMP\mn-b" -headless -addr 127.0.0.1:17862 -udp-port 41312 -name NodeB
```

> 同机双实例可互相通过 mDNS 发现，但请务必用 `-udp-port` 给两个节点分开端口（已在双实例联调中验证）。

## 构建

> 说明：本仓库不包含 Yao-Core（module `yaocore`）源码；如需完整构建 P2P 能力，请在同级目录准备 Yao-Core 仓库（`..\Yao-Core`）。
>
> Windows 桌面壳使用本地 fork 的 Wails 与 go-webview2（`third_party/wails`、`third_party/go-webview2`，通过 `go.mod` 的 `replace` 接入），新增 `CompositionShell`：WebView2 CompositionController + DirectComposition 透明合成，由页面自绘抗锯齿圆角并由窗口透出桌面背景。

环境：Go 1.27+（模块要求见 `go.mod`），无需 Node / npm（前端是纯静态文件，已放在 `frontend/dist` 并 `//go:embed` 进二进制）。

```powershell
# 依赖的两个本地模块通过 replace 指向同级目录
#   ..\Yao-Core  → module yaocore
#   ..\music-lib → module github.com/guohuiyuan/music-lib
go mod tidy

# 桌面版（Go 本地服务 + 系统浏览器/PWA，Windows GUI 子系统）
$env:CGO_ENABLED = "0"
go build -tags "desktop,production" -trimpath -ldflags "-H windowsgui -s -w -X main.version=0.1.110" -o musicnet.exe .

# headless 版（浏览器访问 / 自动化测试）
go build -o musicnet-cli.exe .

# 公网节点发现服务器
go build -trimpath -ldflags "-s -w" -o musicnet-discovery.exe .\cmd\musicnet-discovery
```

### 构建 Windows 安装包

发行安装包使用 NSIS 制作（`installer/musicnet.nsi`），按当前用户安装到 `%LOCALAPPDATA%\Programs\MusicNet`，无需管理员权限，也不需要安装 WebView2 Runtime；安装包只包含 Go 核心 exe 与文档，离线即可完成安装。安装成功后创建开始菜单 / 桌面快捷方式与卸载项；首次启动会以独立应用窗口打开播放器，并可一键安装 PWA 独立窗口。

```powershell
# 先按上面的发行参数构建到 release\MusicNet-Desktop-v0.1.110-windows-amd64\musicnet.exe
makensis installer\musicnet.nsi
```

也可以直接运行 `installer\build_release.ps1` 一键构建 exe、安装包和便携 zip。安装包与便携版都可在完全离线的新机上使用。

## 数据目录结构

```
%APPDATA%\MusicNet\
  settings.json          用户设置（音质 / 平台 / P2P 开关 / 做种 / GD API / 自定义缓存目录 cache_dir / 本地曲库文件夹列表 library_dirs / 缓存容量上限 cache_limit_gb / 公网发现服务器 discovery_url）
  musicnet.db            SQLite：曲目快照、收藏、歌单及条目、历史、曲目→缓存映射
  musicnet.log           运行日志
  artist_links.json      歌手主页链接缓存与本地手动绑定的主页链接
  artist_activity.json   歌手近期动态缓存（全网资讯 + 近期作品）
  share\                 默认下载缓存目录（可在节点页改为任意本机或 NAS 目录；同时也是 P2P 共享内容）
    catalog.json         曲目索引：trackKey → 哈希 / 大小 / 元数据 / 分段（含本地曲库 local:<sha256> 条目）
    local_library.json   本地曲库增量扫描索引（键为绝对路径；可删除，下次扫描会重建）
    audio\<sha256>.p0…   托管缓存音频分段（每段 ≤ 16MB）；本地曲库文件夹中的音乐保留在原位置，不会复制到这里
  p2p\
    identity.json        Yao 节点身份（Ed25519 / X25519）
    card.txt             本机见面卡（YAO1:...）
    peers.json            已知节点（手动添加与自动发现）
    contrib.json          贡献记录与积分账本（被其他节点取用的曲目、对方、流量、积分）
    heat.json             近 7 天单曲 P2P 取用热度统计（按曲目累计独立节点短指纹与每天是否取用的去重记录）
```

## HTTP API（本地，相对路径 `/api/...`）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/status` | 版本、平台列表、设置、缓存统计（含 `cache.dir / default_dir / configured_dir / library_dirs / local_tracks / local_bytes / managed_bytes / limit_bytes / scan`）、节点摘要 |
| GET / PUT | `/api/settings` | 读取 / 修改设置（`quality`、`platform`、`p2p_enabled`、`seeding`、`seed_upload_limit_kb`、`seed_schedule_enabled`、`seed_schedule_start`、`seed_schedule_end`、`gd_api`、`cache_dir`、`library_dirs`、`cache_limit_gb`、`discovery_url`、`device_sync_enabled`、`device_sync_key`） |
| GET | `/api/search?q=&type=tracks\|playlists&page=&page_size=` | 搜索单曲 / 歌单（`platform` 留空 = 聚合网易云/酷我/咪咕/酷狗/QQ/JOOX/Audius/Internet Archive 并去重排序；返回 `page`、`has_more`） |
| GET | `/api/playlist?key=&refresh=1` | 歌单 / 专辑详情与曲目（空快照或 `refresh=1` 时向音源重新拉取；专辑 key 形如 `migu:al:8592`） |
| GET | `/api/album?name=&artist=` | 按专辑名 + 歌手聚合查找专辑 → `{album}`（`kind=album`），之后用 `/api/playlist?key=` 取曲目 |
| GET | `/api/lyric?key=` | 获取歌词（LRC 风格文本，兼容逐字时间标签）：先取曲目自身音源，缺失时在其它平台按「歌名+歌手」匹配 → `{lyric, source}` |
| GET | `/api/comments?key=&limit=` | 获取评论（网易云热门评论 + 最新评论，自动把各平台曲目映射到网易云歌曲，内存缓存 10 分钟）→ `{total, hot, comments, more, netease_id, note}` |
| GET | `/api/radio/stations` | 内置电台目录 → `{stations, sources, categories}`（`mode` 为 `direct` 或 `hls`） |
| GET | `/api/radio/stream/{id}` | 直连 MP3/AAC 电台直播流代理（本地同源，服务端按候选线路自动回退与断线重连，`Content-Type: audio/mpeg`） |
| GET | `/api/radio/hls/{id}/index.m3u8` | HLS 电台清单代理（重写分片 / 密钥地址为本地签名地址） |
| GET | `/api/radio/hls/{id}/res?u=&s=` | HLS 分片 / 密钥代理（HMAC 校验，拒绝未签名地址） |
| POST | `/api/favorite` | 切换收藏 `{type: track\|playlist, key}` → `{favorite}` |
| GET | `/api/favorites?type=tracks\|playlists` | 收藏列表 |
| GET / POST / DELETE | `/api/history` | 播放历史：读取 / 追加 `{key}` / 清空 |
| POST | `/api/prepare` | 准备播放 `{key, quality?}` → `{jobId}`（异步任务） |
| GET | `/api/prepare/{id}` | 任务状态：`phase` / `progress` / `origin`(cache\|p2p\|online) / `peer` / `hash` / `ext` |
| GET | `/api/audio/{hash}` | 音频流（支持 Range，内容寻址即缓存） |
| GET | `/api/cache` | 本地缓存列表（含本地曲库 `local:<sha256>` 条目） |
| POST | `/api/cache/remove` | 删除某首歌的本地缓存文件 `{key}` → `{removed, freed}`，并重新发布共享目录（外部本地曲库条目只从索引移除，绝不删除原文件） |
| POST | `/api/cache/location` | 切换下载缓存目录 `{dir}`（空字符串 = 恢复默认；支持 `~` 与环境变量）；校验路径/写入权限，迁移托管缓存并重新扫描本地曲库（后台任务，返回 `{task}`） |
| POST | `/api/cache/libraries` | 新增一个本地曲库文件夹 `{dir}`（支持 `~` 与环境变量；校验目录存在且可读）并立即扫描，返回 `{task, library_dirs, already_exists}` |
| POST | `/api/cache/libraries/remove` | 从本地曲库列表移除一个文件夹 `{dir}` 并重新扫描（只移出索引，不删除原文件），返回 `{task, library_dirs}` |
| POST | `/api/cache/scan` | 重新扫描所有已添加的本地曲库文件夹并发布，返回 `{task}` |
| GET | `/api/cache/task` | 查询当前/最近一次缓存目录迁移或扫描任务进度 → `{task}` |
| GET / POST | `/api/lists` | 我的歌单：读取 / 新建（`{name}`、`{from_playlist: 歌单key}` 收藏歌单为我的歌单、`{name, keys}`） |
| GET / PATCH / DELETE | `/api/list/{key}` | 歌单详情 `{list, tracks}` / 重命名 `{name}` / 删除歌单 |
| POST | `/api/list/{key}/items` | 加入歌曲 `{key}` 或 `{keys}` → `{list, added, skipped}` |
| POST | `/api/list/{key}/remove` | 移出歌曲 `{key}` → `{list}` |
| GET | `/api/p2p/status` | 节点状态 + 对端列表 + `contribution`（`total_calls / total_bytes / total_points / recent[] / rule`） |
| GET | `/api/runtime/status` | 运行状态：运行时长、CPU、内存 / Go 堆、协程、GC、缓存、日志与更新包占用、P2P 摘要 |
| GET | `/api/runtime/diagnostic` | 导出脱敏诊断 JSON（含运行状态/P2P/更新状态/最近 150 行日志，已清空 GD 音乐台密钥与设备同步码） |
| GET | `/api/device-sync/status` | 设备同步状态（是否开启、同步码是否已设置、最近同步 / 发布、已同步设备列表） |
| POST | `/api/device-sync/sync` | 立即与在线自有设备同步 |
| POST | `/api/device-sync/regenerate` | 重新生成设备同步码 |
| GET | `/api/p2p/heat?refresh=1` | 汇总本机与在线节点的单曲 P2P 取用热度 → `{p2p, generated_at, nodes, peers_online, tracks[]}`（每首含 `title / artist / listeners / serves / score / track_hash`；`refresh=1` 忽略 12 秒缓存） |
| GET | `/api/network/now-playing?refresh=1` | 汇总其他在线节点当前正在听的歌曲 → `{p2p, generated_at, peers_online, nodes, entries[]}`（每条含 `node_id / title / artist / album / cover / duration / updated_at`；`refresh=1` 忽略 3 秒缓存） |
| POST | `/api/now-playing` | 本机上报当前播放状态 `{playing, title?, artist?, album?, cover?, duration?}`；实际是否对外发布由设置 `share_now_playing` 控制 |
| POST | `/api/p2p/peers` | 用见面卡添加节点 `{card}` |
| DELETE | `/api/p2p/peers/{id}` | 移除节点 |
| POST | `/api/p2p/peers/{id}/refresh` | 强制刷新某节点的曲库索引 → `{tracks}` |
| POST | `/api/p2p/publish` | 请求立即重新发布共享内容 |
| GET | `/api/network/playlists?q=&node=&page=&page_size=&refresh=1` | 汇总所有在线节点公开分享的歌单（分页；`q` 可按歌单名 / 节点名 / 歌单内歌曲筛选，`node` 只显示指定节点分享的歌单；`refresh=1` 忽略 20 秒缓存强制拉取） |
| GET | `/api/network/playlist?node=&id=&refresh=1` | 某在线节点共享歌单详情与曲目（同时写入本地曲库快照，可直接播放） |
| POST | `/api/network/playlists/import` | 把某在线节点的共享歌单导入为「我的歌单」`{node, id, name?}` |
| POST | `/api/import/playlist` | 统一导入在线歌单：粘贴网易云 / QQ / 酷狗 / 酷我 / 咪咕 / JOOX / Audius 的分享链接（自动识别音源）或指定平台 + 歌单 ID，导入为「我的歌单」`{platform?, input, name?}`；同一歌单重复导入会更新已有歌单 |
| GET | `/api/artist/links?name=` | 解析歌手主页链接（本地绑定 + MusicBrainz 官网 / 博客 / 社交 + 网易云歌手页，14 天本地缓存；失败来源 30 分钟后重试）→ `{artist, avatar, links[], updated_at}` |
| POST | `/api/artist/links` | 为歌手绑定本机主页链接 `{name, url, label?}`（仅允许 http/https）→ `{artist, avatar, links[], updated_at}` |
| GET | `/api/artist/activity?name=&refresh=0\|1` | 获取歌手近期全网动态（资讯 + 近期作品；30 分钟本地缓存，`refresh=1` 强制刷新，部分来源失败时 8 分钟后重试）→ `{name, avatar, news[], releases[], updated_at, partial?}` |
| GET | `/api/activity/feed?refresh=0\|1` | 汇总收藏歌曲、我的歌单、收藏歌单中所有歌手的近期动态（按出现歌曲数降序，最多 6 个歌手并发，复用 30 分钟动态缓存；后台预热中直接返回缓存快照）→ `{artists[{name, avatar, news[], releases[], updated_at, partial?, song_count}], total_artists, total_news, total_releases, updated_at, partial, refreshed_at, peers_shared?, warming?}` |
| GET | `/api/activity/feed/stream?refresh=0\|1` | 动态汇总的 NDJSON 流式版本：依次发送 `{type:"snapshot", snapshot:{...}}`（立即可用的本机缓存快照）、`{type:"artists", artists:[...], peers_shared}`（合并在线节点共享动态后变化的歌手）、`{type:"artist", artist:{...}}`（每抓完一位过期 / 缺失歌手，仅当资讯 / 作品内容相对已推送快照有新增或变化时才推送）与 `{type:"done", total_artists, total_news, total_releases, updated_at, partial, refreshed_at, peers_shared, warming}` |
| GET | `/api/about` | 关于页信息：`name / version / go_version / os / arch / platform / wails_version / sqlite_version / help_file / changelog_file` |
| GET | `/api/about/help` | 内置使用帮助 `{title, file, markdown}`（正文来自内嵌的 `docs/HELP.md`） |
| GET | `/api/about/changelog` | 内置版本更新日志 `{title, file, markdown}`（正文来自内嵌的 `docs/RELEASE_NOTES.md`） |

## 项目结构

```
main.go                   入口：参数、日志、Wails 窗口 / headless HTTP
internal/
  model/                  曲目 / 歌单 / 历史模型与 key 规则
  config/                 settings.json 读写、默认数据目录
  source/                 音源管理层：music-lib 主源 + GD 音乐台备用 + 海外开放音源（Audius / Internet Archive）
  radio/                  内置国内电台目录（台名、频率、地区、广播源、类型、多线路上游地址）
  library/                SQLite 曲库（快照、收藏、歌单、历史、缓存映射）
  cache/                  内容寻址缓存库（catalog.json + audio/*.pN；本地曲库扫描、增量索引、标签/时长探测与跨目录迁移）
  p2p/                    Yao 节点封装：身份、发现、目录发布、按曲目取回
  artist/                 歌手主页解析与本地绑定、歌手近期资讯与新作品缓存
  server/                 本地 HTTP API + prepare 任务 + 电台直播 / HLS 代理
  core/                   启动装配
frontend/dist/            纯静态前端（index.html / style.css / app.js / hls.min.js）
docs/ARCHITECTURE.md      架构与协议细节、验证记录
docs/HELP.md              内置使用帮助（关于页弹窗内容源，随二进制内嵌）
docs/RELEASE_NOTES.md     版本更新日志（关于页更新日志弹窗内容源，随二进制内嵌）
release/                  本地发行包（v0.1.0 起）
```

## 已知限制（MVP）

- Yao DHT 的本地值存储是**内存态**（索引与兜底存储上限 131072 条 / 512MB，无磁盘持久化）：重启后会重新发布共享内容；共享音频本体从磁盘按需读取、不常驻 DHT 内存，缓存的音频文件在磁盘上不受影响。
- 发布 / 取回默认受 Yao 出站限速（20 RPC/秒）约束；多节点取回会并行分块，本机做种上传也可在节点页设置 KB/s 限速与允许做种时段（仅限制音乐音频上传，目录 / 歌单 / 更新包不在此限）。
- 音频按 16MB 分段，每段单独作为一个 chunk 文件发布（Yao chunk 层单文件约 21MB 上限）。
- GD 音乐台接口在本机网络环境当前不可用（HTTP 521），网易云解析在 music-lib 失败时才走 GD 兜底；`gd_api` 可在设置里修改。
- 海外补充源：Audius 与 Internet Archive 无需配置。Free Music Archive 官方已关闭公开 API 并禁止热链与检索抓取，未接入实时音源。
- 暂未实现：做种白名单、跨源同曲音频指纹；跨源同曲匹配仍只做保守的元数据判定（歌名/歌手/时长/专辑），歌名带括号的版本（Live、伴奏等）不会互相匹配。

## 说明

本项目仅供个人学习与本地使用，音乐内容来自公开在线接口，版权归原作者与平台所有。
