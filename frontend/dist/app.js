/* MusicNet Desktop 前端（无框架 SPA） */
(() => {
  'use strict';

  const $ = (sel, root = document) => root.querySelector(sel);
  const audio = $('#audio');

  const ICON = {
    play: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.5v13l11-6.5z"/></svg>',
    pause: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="6.5" y="5" width="4" height="14" rx="1"/><rect x="13.5" y="5" width="4" height="14" rx="1"/></svg>',
    prev: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M7 5h2v14H7zM19 5.5v13L9.5 12z"/></svg>',
    next: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M15 5h2v14h-2zM5 5.5v13L14.5 12z"/></svg>',
    heart: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 20s-7-4.6-9.2-9C1.2 7.6 3.2 4 6.8 4c2 0 3.7 1 5.2 2.8C13.5 5 15.2 4 17.2 4c3.6 0 5.6 3.6 4 7-2.2 4.4-9.2 9-9.2 9z"/></svg>',
    vol: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M4 9v6h4l5 4V5L8 9z"/><path d="M16 8.5a5 5 0 010 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>',
    mute: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M4 9v6h4l5 4V5L8 9z"/><path d="M16.5 9.5l4.5 5m0-5l-4.5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>',
    spinner: '<svg class="spinner" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"><path d="M12 3a9 9 0 109 9"/></svg>',
    plus: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>',
    close: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg>',
    modeRepeat: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 2l4 4-4 4"/><path d="M3 11v-1a4 4 0 014-4h14"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v1a4 4 0 01-4 4H3"/></svg>',
    modeSingle: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 2l4 4-4 4"/><path d="M3 11v-1a4 4 0 014-4h14"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v1a4 4 0 01-4 4H3"/><path d="M11.4 10.4l1.7-1.2v5.2"/></svg>',
    modeShuffle: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M16 3h5v5"/><path d="M4 20L21 3"/><path d="M21 16v5h-5"/><path d="M15 15l6 6"/><path d="M4 4l5 5"/></svg>',
    modeOrder: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6h16"/><path d="M4 12h11"/><path d="M4 18h9"/><path d="M17 15l3.5 3-3.5 3"/></svg>',
    eq: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 4v16M12 4v16M18 4v16"/><circle cx="6" cy="9" r="2.2" fill="currentColor" stroke="none"/><circle cx="12" cy="15" r="2.2" fill="currentColor" stroke="none"/><circle cx="18" cy="8" r="2.2" fill="currentColor" stroke="none"/></svg>',
    chevronDown: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9l6 6 6-6"/></svg>',
    globe: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.8 3.1 2.8 14.9 0 18M12 3c-2.8 3.1-2.8 14.9 0 18"/></svg>',
    palette: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a9 9 0 100 18h1.1a2.2 2.2 0 001.7-3.6c-.7-.9 0-2.3 1.1-2.3H18a3 3 0 003-3c0-5-4-9-9-9z"/><circle cx="7.5" cy="11.2" r="1.1" fill="currentColor" stroke="none"/><circle cx="10.2" cy="7.3" r="1.1" fill="currentColor" stroke="none"/><circle cx="14.4" cy="7.1" r="1.1" fill="currentColor" stroke="none"/></svg>',
    check: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.5 4.5L19 7"/></svg>',
    winMin: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M5 12h14"/></svg>',
    winMax: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><rect x="5" y="5" width="14" height="14" rx="1.5"/></svg>',
    winRestore: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><rect x="4.5" y="8.5" width="11" height="11" rx="1.5"/><path d="M8.5 8.5V6.5a1.5 1.5 0 011.5-1.5h8a1.5 1.5 0 011.5 1.5v8a1.5 1.5 0 01-1.5 1.5h-2"/></svg>',
    winClose: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg>',
    install: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12m0 0l-4.5-4.5M12 15l4.5-4.5M4 19h16"/></svg>',
    download: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12m0 0l-4.5-4.5M12 15l4.5-4.5M4 19h16"/></svg>',
  };

  const PLAY_MODES = {
    repeat: { label: '列表循环', icon: () => ICON.modeRepeat },
    single: { label: '单曲循环', icon: () => ICON.modeSingle },
    shuffle: { label: '列表随机', icon: () => ICON.modeShuffle },
    order: { label: '顺序播放', icon: () => ICON.modeOrder },
  };
  const PLAY_MODE_ORDER = ['repeat', 'single', 'shuffle', 'order'];

  // 音效模式：10 段均衡器预设，Web Audio 串联在 audio 元素与输出之间
  const EQ_BANDS = [32, 64, 125, 250, 500, 1000, 2000, 4000, 8000, 16000];
  const EQ_PRESET_ORDER = ['off', 'pop', 'rock', 'classical', 'jazz', 'bass', 'vocal', 'electronic', 'soft'];
  const EQ_PRESETS = {
    off: { label: '原声（关闭）', gains: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0] },
    pop: { label: '流行', gains: [-1, 0, 2, 3, 3, 1, 0, -1, -1, -1] },
    rock: { label: '摇滚', gains: [4, 3, 2, 0, -1, 0, 2, 3, 4, 4] },
    classical: { label: '古典', gains: [4, 3, 2, 1, 0, -1, 0, 1, 2, 3] },
    jazz: { label: '爵士', gains: [3, 2, 1, 2, 0, -1, 0, 1, 2, 3] },
    bass: { label: '低音增强', gains: [7, 6, 5, 3, 1, 0, -1, -2, -2, -1] },
    vocal: { label: '人声', gains: [-3, -2, -1, 2, 5, 4, 3, 1, 0, -2] },
    electronic: { label: '电子', gains: [5, 4, 2, 0, -2, 1, 3, 4, 5, 5] },
    soft: { label: '轻音乐', gains: [2, 1, 0, 1, 2, 2, 1, 0, 1, 2] },
  };

  const QUALITY_OPTS = [
    ['standard', '标准 128k'],
    ['higher', '较高 192k'],
    ['high', '高品质 320k'],
    ['lossless', '无损 FLAC'],
  ];

  const SYSTEM_LANG = 'system';
  const UI_STYLES = [
    { id: 'default', label: '经典深色' },
    { id: 'smooth', label: '透明玻璃' },
    { id: 'light', label: '云白亮色' },
  ];
  const UI_STYLE_KEY = 'musicnet.uiStyle';

  const S = {
    lang: resolveSystemLang(),
    langPref: SYSTEM_LANG,
    uiStyle: 'default',
    view: 'search', // search | playlist | lists | list | shared | radio | history | feed | p2p
    status: null,
    platforms: [],
    settings: { quality: 'high', platform: 'netease', p2p_enabled: true, seeding: true, share_now_playing: true, language: SYSTEM_LANG, seed_upload_limit_kb: 0, seed_schedule_enabled: false, seed_schedule_start: '00:00', seed_schedule_end: '00:00', ui_style: 'default', seed_whitelist_enabled: false, seed_whitelist_include_local: false },
    search: { q: '', platform: '', type: 'tracks', loading: false, error: '', tracks: [], playlists: [], searched: false, page: 1, pageSize: 20, hasMore: false },
    playlistView: null, // { key, playlist, tracks, loading, error }
    playlistFrom: null, // 打开歌单/专辑前所在的视图（决定返回按钮回哪里）
    lists: { items: [], loading: false },
    listView: null, // { key, list, tracks, loading, error }
    shared: { tab: 'playlists', node: '', q: '', page: 1, pageSize: 20, loading: false, error: '', items: [], allItems: [], total: 0, hasMore: false, nodes: 0, online: 0, p2p: true, streaming: false, seq: 0, abort: null, syncQueued: false, seeded: false, seedItems: [], freshItems: [], freshOwners: [] },
    // 后台提前汇总的在线节点共享歌单，进入「共享歌单」页时可直接渲染，再在后台刷新
    sharedCache: { at: 0, allItems: [], online: 0, nodes: 0, p2p: true, peerSig: '', loading: false, seq: 0, abort: null },
    sharedDetail: null, // { node, id, playlist, tracks, loading, error }
    radio: { stations: [], sources: [], categories: [], loaded: false, loading: false, error: '', q: '', cat: '全部', source: '', buffering: false, currentId: null },
    modal: null, // { type, title, key?, trackKey?, name? }
    menu: null, // 曲目右键菜单 { key, ctx }
    favorites: { tracks: [], playlists: [], loading: false }, // 收藏并入「歌单」页
    history: [],
    feed: { data: null, loading: false, refreshing: false, streaming: false, abort: null, error: '', tab: 'all', newsLimit: 40, releaseLimit: 24, loadedAt: 0, seq: 0, warmTimer: null, warmPolls: 0, patchTimer: null },
    p2p: { status: null, peers: [], cardInput: '', error: '', contrib: null, connLog: [] },
    listExpanded: {}, // 节点/更新页长记录列表是否已展开全部
    health: null, // /api/p2p/health：节点健康诊断
    offline: { playlists: {}, task: null, loading: false, timer: null, lastState: '' },
    whitelist: { playlists: {}, allowed_hashes: 0, loading: false },
    runtime: null, // /api/runtime/status：进程资源与存储占用
    deviceSync: null, // /api/device-sync/status：自有设备同步状态
    heat: { data: null, map: {}, loading: false },
    now: { data: null, loading: false, error: '', seq: 0, at: 0, peerSig: '' },
    upd: { status: null, loading: false, polling: false, error: '' },
    about: { info: null, loading: false, error: '', help: null, helpLoading: false, helpError: '', changelog: null, changelogLoading: false, changelogError: '' },
    cache: { input: null, libInput: '', limitInput: null, seedLimitInput: null, seedStartInput: null, seedEndInput: null, task: null, polling: false },
    queue: [],
    queueIndex: -1,
    current: null, // { track, hash, ext, origin, peer, peerName }
    prep: { active: false, phase: '', progress: 0, note: '', error: '' },
    playing: false,
    failStreak: 0, // 连续播放失败次数（自动跳过用，成功开始播放后清零）
    playMode: 'repeat', // repeat 列表循环 | single 单曲循环 | shuffle 列表随机 | order 顺序播放
    showLyric: false, // 底栏歌词开关：开启后在底栏直接显示当前歌词行
    normEnabled: false, // 响度均衡（Web Audio 压缩器）
    fadeSec: 0, // 淡入淡出衔接秒数：0 关闭 / 3 / 5
    miniMode: false, // 迷你 / 桌面歌词模式（桌面端置顶小窗）
    miniPinned: true, // 迷你窗口是否始终置顶
    positions: {}, // 每首曲目的续播进度（秒）
    pendingSeek: null, // { key, pos, applied } 准备完成后恢复播放位置
    prefetchKey: '', // 已提前预热的下一首曲目 key
    fp: null, // /api/fingerprint：音频指纹与重复歌曲
    eqPreset: 'off', // 音效模式：off/pop/rock/classical/jazz/bass/vocal/electronic/soft
    np: { open: false, tab: 'lyric' }, // 单曲播放界面（唱片 + 歌词 / 评论）
    lyric: { key: null, loading: false, error: '', lines: [], idx: -1, lockedUntil: 0 },
    comment: { key: null, loading: false, error: '', data: null },
  };

  // 歌词 / 评论会话内缓存
  const lyricCache = new Map(); // key -> { lines } | { lines: [], error }
  let nowReportSig = JSON.stringify({ playing: false });
  let nowReportTimer = null;

  function reportNowPlaying(immediate = false) {
    const cur = S.current;
    const track = cur && cur.track;
    const active = !!(S.playing && track && track.name);
    const payload = active
      ? {
          playing: true,
          title: String(track.name || ''),
          artist: String(track.artist || ''),
          album: String(track.album || ''),
          cover: String(track.cover || ''),
          duration: Number(track.duration) || 0,
        }
      : { playing: false };
    const sig = JSON.stringify(payload);
    if (sig === nowReportSig) return;
    nowReportSig = sig;
    if (nowReportTimer) { clearTimeout(nowReportTimer); nowReportTimer = null; }
    const send = () => {
      nowReportTimer = null;
      api('POST', '/api/now-playing', payload).catch(() => { nowReportSig = ''; });
    };
    if (immediate) send();
    else nowReportTimer = setTimeout(send, 250);
    // 系统媒体键 / Windows SMTC：标题、封面与播放控制同步到系统媒体面板。
    if ('mediaSession' in navigator) {
      try {
        if (track && track.name && typeof MediaMetadata !== 'undefined') {
          const art = track.cover ? [{ src: String(track.cover), sizes: '512x512', type: 'image/jpeg' }] : [];
          navigator.mediaSession.metadata = new MediaMetadata({
            title: String(track.name || ''),
            artist: String(track.artist || ''),
            album: String(track.album || ''),
            artwork: art,
          });
        } else {
          navigator.mediaSession.metadata = null;
        }
        navigator.mediaSession.playbackState = S.playing ? 'playing' : 'paused';
      } catch (_) { /* ignore */ }
    }
  }

  function setupMediaSession() {
    if (!('mediaSession' in navigator)) return;
    const set = (action, fn) => { try { navigator.mediaSession.setActionHandler(action, fn); } catch (_) { /* ignore */ } };
    set('play', () => { if (!S.prep.active && S.current && S.current.hash) audio.play().catch(() => {}); else if (S.queue.length) playTrack(S.queue[Math.max(0, S.queueIndex)], S.queue); });
    set('pause', () => audio.pause());
    set('previoustrack', () => prevTrack());
    set('nexttrack', () => nextTrack());
    set('seekbackward', (d) => { try { audio.currentTime = Math.max(0, audio.currentTime - ((d && d.seekOffset) || 10)); } catch (_) { /* ignore */ } });
    set('seekforward', (d) => { try { audio.currentTime = Math.min(audio.duration || 1e9, audio.currentTime + ((d && d.seekOffset) || 10)); } catch (_) { /* ignore */ } });
    set('seekto', (d) => { if (d && d.seekTime != null) { try { audio.currentTime = d.seekTime; } catch (_) { /* ignore */ } } });
  }
  const commentCache = new Map(); // key -> CommentsResult

  // PWA 安装与独立窗口状态
  const pwaState = { deferred: null, installed: false, promptShown: false };

  // ---------- 工具 ----------

  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

  function esc(s) {
    return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function T(s, vars) {
    return (window.mnT ? window.mnT(S.lang, s, vars) : String(s ?? ''));
  }

  // 通用自定义下拉：样式与整体界面统一，菜单展开不会被定时刷新重绘打断。
  function ddHtml({ name, options, value, cls = '', inputId = '', title = '', ariaLabel = '', up = false }) {
    const opts = (options || []).map((o) => (typeof o === 'string' ? { value: o, label: o } : o));
    const cur = opts.find((o) => String(o.value) === String(value ?? '')) || opts[0] || { value: '', label: '' };
    const label = ariaLabel || title || '';
    return `<div class="dd ${cls} ${up ? 'up' : ''}" data-dd="${esc(name)}">
      ${inputId ? `<input type="hidden" id="${esc(inputId)}" value="${esc(String(cur.value ?? ''))}">` : ''}
      <button type="button" class="dd-btn" data-dd-toggle aria-haspopup="listbox" aria-expanded="false"${title ? ` title="${esc(title)}"` : ''}${label ? ` aria-label="${esc(label)}"` : ''}>
        <span class="dd-label">${esc(cur.label)}</span>
        <span class="dd-chev">${ICON.chevronDown}</span>
      </button>
      <div class="dd-menu" role="listbox"${label ? ` aria-label="${esc(label)}"` : ''} hidden>
        ${opts.map((o) => {
          const on = String(o.value) === String(cur.value);
          return `<button type="button" class="dd-opt${on ? ' on' : ''}" role="option" aria-selected="${on}" data-dd-value="${esc(String(o.value ?? ''))}">
            <span class="dd-opt-label">${esc(o.label)}</span>${on ? `<span class="dd-check">${ICON.check}</span>` : ''}
          </button>`;
        }).join('')}
      </div>
    </div>`;
  }

  function closeDropdown(dd) {
    if (!dd) return;
    const btn = dd.querySelector('[data-dd-toggle]');
    const menu = dd.querySelector('.dd-menu');
    if (menu) menu.hidden = true;
    dd.classList.remove('open');
    if (btn) { btn.classList.remove('open'); btn.setAttribute('aria-expanded', 'false'); }
  }

  function closeAllDropdowns(except) {
    document.querySelectorAll('.dd.open').forEach((dd) => { if (!except || dd !== except) closeDropdown(dd); });
    closeStyleMenu();
  }

  function toggleDropdown(dd) {
    if (!dd) return;
    const btn = dd.querySelector('[data-dd-toggle]');
    const menu = dd.querySelector('.dd-menu');
    const willOpen = menu ? menu.hidden : false;
    closeAllDropdowns(dd);
    if (!willOpen) { closeDropdown(dd); return; }
    closeLangMenu();
    closeStyleMenu();
    dd.classList.add('open');
    if (btn) { btn.classList.add('open'); btn.setAttribute('aria-expanded', 'true'); }
    if (menu) {
      menu.hidden = false;
      const on = menu.querySelector('.dd-opt.on') || menu.querySelector('.dd-opt');
      if (on) on.scrollIntoView({ block: 'nearest' });
    }
  }

  function setDropdownValue(dd, value, label) {
    if (!dd) return;
    const val = String(value ?? '');
    dd.dataset.ddValue = val;
    const lbl = dd.querySelector('.dd-label');
    if (lbl) lbl.textContent = label;
    dd.querySelectorAll('.dd-opt').forEach((o) => {
      const on = String(o.dataset.ddValue ?? '') === val;
      o.classList.toggle('on', on);
      o.setAttribute('aria-selected', String(on));
      const old = o.querySelector('.dd-check');
      if (on && !old) o.insertAdjacentHTML('beforeend', `<span class="dd-check">${ICON.check}</span>`);
      if (!on && old) old.remove();
    });
    const inp = dd.querySelector('input[type="hidden"]');
    if (inp) inp.value = val;
  }

  async function selectDropdownOption(dd, opt) {
    if (!dd || !opt) return;
    const value = opt.dataset.ddValue || '';
    const labelEl = opt.querySelector('.dd-opt-label');
    const label = labelEl ? labelEl.textContent : '';
    setDropdownValue(dd, value, label);
    closeDropdown(dd);
    const kind = dd.dataset.dd;
    if (kind === 'quality') await saveSettings({ quality: value });
    else if (kind === 'radio-source') {
      S.radio.source = value;
      renderRadioList();
    }
  }

  // 轻量 Markdown 渲染（用于内置帮助文件，先转义再生成安全 HTML）。
  function inlineMd(s) {
    return esc(s)
      .replace(/`([^`]+)`/g, '<code>$1</code>')
      .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  }

  function mdToHtml(md) {
    const lines = String(md || '').replace(/\r\n?/g, '\n').split('\n');
    const out = [];
    let i = 0;
    const listRe = /^\s*[-*]\s+(.*)$/;
    const olRe = /^\s*\d+\.\s+(.*)$/;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }
      if (line.trim().startsWith('```')) {
        const code = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith('```')) { code.push(lines[i]); i++; }
        if (i < lines.length) i++;
        out.push(`<pre class="help-code"><code>${esc(code.join('\n'))}</code></pre>`);
        continue;
      }
      const hm = line.match(/^(#{1,4})\s+(.*)$/);
      if (hm) {
        const lvl = Math.min(5, hm[1].length + 1);
        out.push(`<h${lvl}>${inlineMd(hm[2])}</h${lvl}>`);
        i++;
        continue;
      }
      if (/^---+$/.test(line.trim())) { out.push('<hr>'); i++; continue; }
      if (/^>\s?/.test(line)) { out.push(`<blockquote>${inlineMd(line.replace(/^>\s?/, ''))}</blockquote>`); i++; continue; }
      if (listRe.test(line)) {
        const items = [];
        while (i < lines.length) {
          const m = lines[i].match(listRe);
          if (!m) break;
          items.push(`<li>${inlineMd(m[1])}</li>`);
          i++;
        }
        out.push(`<ul>${items.join('')}</ul>`);
        continue;
      }
      if (olRe.test(line)) {
        const items = [];
        while (i < lines.length) {
          const m = lines[i].match(olRe);
          if (!m) break;
          items.push(`<li>${inlineMd(m[1])}</li>`);
          i++;
        }
        out.push(`<ol>${items.join('')}</ol>`);
        continue;
      }
      const para = [line];
      i++;
      while (i < lines.length && lines[i].trim()
        && !/^(#{1,4}\s|```|---+$|>\s?|\s*[-*]\s+|\s*\d+\.\s+)/.test(lines[i])) {
        para.push(lines[i]);
        i++;
      }
      out.push(`<p>${para.map(inlineMd).join('<br>')}</p>`);
    }
    return out.join('\n');
  }

  function langTag() {
    return S.lang === 'zh-CN' ? 'zh-CN' : (S.lang || 'zh-CN');
  }

  function explicitLangSupported(id) {
    return !!(window.I18N_LANGS || []).some((l) => l.id === id && l.id !== SYSTEM_LANG);
  }

  function normalizeLangPref(raw) {
    const v = String(raw ?? '').trim();
    if (!v || v === SYSTEM_LANG) return SYSTEM_LANG;
    return explicitLangSupported(v) ? v : SYSTEM_LANG;
  }

  function resolveSystemLang() {
    const nav = (typeof navigator !== 'undefined' && navigator) || {};
    const list = [];
    if (Array.isArray(nav.languages) && nav.languages.length) list.push(...nav.languages);
    if (nav.language) list.push(nav.language);
    for (const raw of list) {
      const base = String(raw || '').toLowerCase().split(/[-_]/)[0];
      if (base === 'zh') return 'zh-CN';
      if (base === 'en' || base === 'ja' || base === 'ko' || base === 'ru' || base === 'es') return base;
    }
    return 'en';
  }

  function resolveLangPref(pref) {
    const p = normalizeLangPref(pref);
    return p === SYSTEM_LANG ? resolveSystemLang() : p;
  }

  function applyStaticI18n() {
    document.documentElement.lang = langTag();
    document.querySelectorAll('[data-i18n]').forEach((el) => { el.textContent = T(el.dataset.i18n); });
    document.querySelectorAll('[data-i18n-title]').forEach((el) => { el.title = T(el.dataset.i18nTitle); });
    document.querySelectorAll('[data-i18n-aria]').forEach((el) => { el.setAttribute('aria-label', T(el.dataset.i18nAria)); });
    document.querySelectorAll('[data-i18n-alt]').forEach((el) => { el.alt = T(el.dataset.i18nAlt); });
  }

  function fmtTime(sec) {
    sec = Number(sec);
    if (!isFinite(sec) || sec < 0) return '0:00';
    sec = Math.floor(sec);
    const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
    return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}` : `${m}:${String(s).padStart(2, '0')}`;
  }

  function fmtBytes(n) {
    n = Number(n) || 0;
    if (n >= 1 << 30) return (n / (1 << 30)).toFixed(2) + ' GB';
    if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB';
    if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + ' KB';
    return n + ' B';
  }

  function fmtWhen(ms) {
    if (!ms) return '—';
    const d = new Date(ms), now = Date.now(), diff = now - ms;
    if (diff < 60e3) return T('刚刚');
    if (diff < 3600e3) return T('{n} 分钟前', { n: Math.floor(diff / 60e3) });
    const pad = (x) => String(x).padStart(2, '0');
    const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
    if (d.toDateString() === new Date().toDateString()) return T('今天 {time}', { time: hm });
    return `${d.getMonth() + 1}-${d.getDate()} ${hm}`;
  }

  async function api(method, path, body) {
    const opts = { method, headers: {} };
    if (body !== undefined) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    let res;
    try {
      res = await fetch(path, opts);
    } catch (e) {
      throw new Error(T('无法连接本地服务'));
    }
    const text = await res.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch (_) { /* 非 JSON */ }
    }
    if (!res.ok) throw new Error((data && data.error) || T('请求失败（{status}）', { status: res.status }));
    return data;
  }

  function toast(msg) {
    const wrap = $('#toasts');
    if (!wrap) return;
    const el = document.createElement('div');
    el.className = 'toast';
    el.textContent = T(msg);
    wrap.appendChild(el);
    setTimeout(() => {
      el.classList.add('out');
      setTimeout(() => el.remove(), 280);
    }, 3400);
  }

  // 仅允许 http/https 外链；Wails 壳内用系统默认浏览器打开，浏览器模式新开标签页。
  function openExternalUrl(raw) {
    let u;
    try { u = new URL(String(raw || '').trim()); } catch (_) { u = null; }
    if (!u || (u.protocol !== 'http:' && u.protocol !== 'https:')) {
      toast(T('请输入 http:// 或 https:// 开头的主页链接'));
      return false;
    }
    const rt = window.runtime;
    if (rt && typeof rt.BrowserOpenURL === 'function') {
      try { rt.BrowserOpenURL(u.href); return true; } catch (_) { /* 回退浏览器打开 */ }
    }
    try { window.open(u.href, '_blank', 'noopener'); } catch (_) { /* ignore */ }
    return true;
  }

  function artistLinkLabel(l) {
    const kind = l && l.kind;
    if (kind === 'homepage') return T('官方网站');
    if (kind === 'blog') return T('博客');
    if (kind === 'bandcamp') return 'Bandcamp';
    if (kind === 'netease') return T('网易云音乐歌手页');
    if (kind === 'douyin') return T('抖音');
    if (kind === 'weibo') return T('微博');
    if (kind === 'bilibili') return T('哔哩哔哩');
    if (kind === 'xiaohongshu') return T('小红书');
    if (kind === 'youtube') return T('YouTube 频道');
    if (kind === 'x') return 'X';
    if (kind === 'facebook') return 'Facebook';
    if (kind === 'instagram') return 'Instagram';
    if (kind === 'custom') return T((l && l.label) || '我的绑定');
    if (kind === 'social' || kind === 'video') return T((l && l.label) || (kind === 'social' ? '社交主页' : '视频频道'));
    return T((l && l.label) || '主页');
  }

  function artistLinkHost(raw) {
    try {
      const u = new URL(String(raw || ''));
      return u.hostname.replace(/^www\./i, '');
    } catch (_) { return ''; }
  }

  async function openArtistHomepage(rawArtist) {
    const artist = String(rawArtist || '').trim();
    if (!artist) { toast(T('歌曲没有歌手信息')); return; }
    const reqName = artist;
    openModal({ type: 'artist-links', title: '歌手主页', name: reqName, artist: reqName, loading: true, links: [], avatar: '', bindUrl: '' });
    try {
      const r = await api('GET', '/api/artist/links?name=' + encodeURIComponent(reqName));
      if (!S.modal || S.modal.type !== 'artist-links' || S.modal.name !== reqName) return;
      S.modal.loading = false;
      S.modal.links = r.links || [];
      S.modal.avatar = r.avatar || '';
      S.modal.artist = r.artist || reqName;
      S.modal.error = '';
      renderModal();
    } catch (e) {
      if (!S.modal || S.modal.type !== 'artist-links' || S.modal.name !== reqName) return;
      S.modal.loading = false;
      S.modal.links = [];
      S.modal.error = e.message || '';
      renderModal();
    }
  }

  async function openArtistActivity(rawArtist) {
    const artist = String(rawArtist || '').trim();
    if (!artist) { toast(T('歌曲没有歌手信息')); return; }
    const reqName = artist;
    openModal({
      type: 'artist-activity', title: '作者动态', name: reqName, artist: reqName,
      loading: true, refreshing: false, news: [], releases: [], avatar: '',
      updated_at: 0, partial: false, error: '',
    });
    await loadArtistActivity(reqName, false);
  }

  async function loadArtistActivity(reqName, forceRefresh) {
    const m = S.modal;
    if (!m || m.type !== 'artist-activity' || m.name !== reqName) return;
    if (forceRefresh) { m.refreshing = true; renderModal(); }
    try {
      const path = '/api/artist/activity?name=' + encodeURIComponent(reqName) + (forceRefresh ? '&refresh=1' : '');
      const r = await api('GET', path);
      if (!S.modal || S.modal.type !== 'artist-activity' || S.modal.name !== reqName) return;
      S.modal.loading = false;
      S.modal.refreshing = false;
      S.modal.news = Array.isArray(r.news) ? r.news : [];
      S.modal.releases = Array.isArray(r.releases) ? r.releases : [];
      S.modal.avatar = r.avatar || '';
      S.modal.artist = r.artist || r.name || reqName;
      S.modal.updated_at = r.updated_at || 0;
      S.modal.partial = !!r.partial;
      S.modal.error = '';
      renderModal();
    } catch (e) {
      if (!S.modal || S.modal.type !== 'artist-activity' || S.modal.name !== reqName) return;
      S.modal.loading = false;
      S.modal.refreshing = false;
      if (forceRefresh && ((S.modal.news || []).length || (S.modal.releases || []).length)) {
        toast(e.message || T('刷新失败'));
        renderModal();
        return;
      }
      S.modal.error = e.message || '';
      renderModal();
    }
  }

  async function refreshArtistActivity() {
    const m = S.modal;
    if (!m || m.type !== 'artist-activity' || m.loading || m.refreshing) return;
    await loadArtistActivity(m.name, true);
  }

  async function bindArtistHomepage() {
    const m = S.modal;
    if (!m || m.type !== 'artist-links' || m.loading) return;
    const input = document.querySelector('#modal-root #artist-bind-input');
    const raw = (input ? input.value : (m.bindUrl || '')).trim();
    if (!raw) { toast(T('请输入 http:// 或 https:// 开头的主页链接')); return; }
    let u;
    try { u = new URL(raw); } catch (_) { u = null; }
    if (!u || (u.protocol !== 'http:' && u.protocol !== 'https:')) {
      toast(T('请输入 http:// 或 https:// 开头的主页链接'));
      return;
    }
    const btn = document.querySelector('#modal-root [data-act="artist-bind-confirm"]');
    if (btn) btn.disabled = true;
    try {
      const r = await api('POST', '/api/artist/links', { name: m.artist || m.name, url: u.href });
      if (S.modal !== m) return;
      m.links = r.links || [];
      m.avatar = r.avatar || m.avatar || '';
      m.bindUrl = '';
      m.error = '';
      renderModal();
      toast(T('已绑定歌手主页'));
    } catch (e) {
      if (btn) btn.disabled = false;
      toast(e.message);
    }
  }

  async function copyText(text) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      toast('已复制到剪贴板');
    } catch (_) {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.cssText = 'position:fixed;opacity:0';
      document.body.appendChild(ta);
      ta.select();
      try { document.execCommand('copy'); toast('已复制到剪贴板'); } catch (e) { toast('复制失败，请手动选择文本复制'); }
      ta.remove();
    }
  }

  function phaseText(job) {
    const map = {
      queued: '排队中…',
      cache_check: '检查本地缓存…',
      probing: '查找在线节点…',
      p2p_fetch: '从在线节点取回',
      p2p_save: '校验并写入缓存…',
      online_resolve: '解析在线音源…',
      online_fallback: '尝试其它音源…',
      online_download: '在线下载中',
      saving: '校验并写入缓存…',
      done: '完成',
      error: '失败',
    };
    let t = T(map[job.phase] || job.phase || '');
    if (job.phase === 'online_download' || job.phase === 'p2p_fetch') {
      if (job.progress > 0) t += ` ${job.progress}%`;
    }
    return t;
  }

  // ---------- 视图模板 ----------

  function coverFromTracks(tracks) {
    if (!Array.isArray(tracks)) return '';
    for (const t of tracks) {
      const url = t && (t.cover || t.Cover);
      if (url) return url;
    }
    return '';
  }

  function coverHtml(url, fallback = '♪', backup = '') {
    const bk = backup && backup !== url ? ` data-fallback="${esc(backup)}"` : '';
    const onerr = bk
      ? `if(this.dataset.fallback){this.src=this.dataset.fallback;this.removeAttribute('data-fallback')}else{this.remove()}`
      : `this.remove()`;
    return `<div class="cover-wrap"><div class="cover-ph">${fallback}</div>${url ? `<img src="${esc(url)}" referrerpolicy="no-referrer" loading="lazy" decoding="async"${bk} onerror="${onerr}">` : ''}</div>`;
  }

  function heatMatchKey(name, artist) {
    const norm = (v) => String(v == null ? '' : v).trim().toLowerCase().replace(/\s+/g, ' ');
    return norm(name) + '\u0001' + norm(artist);
  }

  function heatInfoFor(t) {
    if (!t || !t.name || !S.heat || !S.heat.map) return null;
    const h = S.heat.map[heatMatchKey(t.name, t.artist || '')];
    return h && Number(h.score) > 0 ? h : null;
  }

  function trackRow(t, i, ctx, left) {
    const isCur = S.current && S.current.track && S.current.track.key === t.key;
    const badges = [];
    const ht = heatInfoFor(t);
    if (ht) {
      const tip = T('近 7 天 {listeners} 个节点取用过 · 有效取用 {serves} 次（同一节点每天只计 1 次）', { listeners: Number(ht.listeners) || 0, serves: Number(ht.serves) || 0 });
      badges.push(`<span class="badge heat" title="${esc(tip)}">${T('P2P 热度 {n}', { n: Number(ht.score) || 0 })}</span>`);
    }
    if (t.cached) badges.push(`<span class="badge ok">${T('本地')}</span>`);
    if (t.favorite) badges.push(`<span class="badge fav">${T('已收藏')}</span>`);
    const idx = left != null ? `<span class="t-when">${esc(left)}</span>` : (isCur
      ? `<span class="eq ${S.playing ? '' : 'paused'}"><i></i><i></i><i></i></span>`
      : String(i + 1).padStart(2, '0'));
    const actionBtn = ctx === 'list'
      ? ''
      : `<button class="icon-btn t-fav" data-act="add-to-list" data-key="${esc(t.key)}" title="${T('添加到歌单')}">${ICON.plus}</button>`;
    const albumCell = t.album
      ? `<button class="t-album t-album-link" data-act="open-album" data-name="${esc(t.album)}" data-artist="${esc(t.artist || '')}" title="${T('查看专辑「{album}」', { album: esc(t.album) })}">${esc(t.album)}</button>`
      : `<div class="t-album"></div>`;
    return `<div class="track-row ${left != null ? 'has-when' : ''} ${isCur ? 'playing' : ''}" data-act="play" data-ctx="${ctx}" data-key="${esc(t.key)}" data-idx="${i}" title="${T('单击播放 · 右键更多')}">
      <div class="t-idx">${idx}</div>
      <div class="t-main">
        <div class="t-name"><span class="t-title">${esc(t.name)}</span>${badges.join('')}</div>
        <div class="t-sub">${esc(t.artist || T('未知歌手'))}${t.album ? ' · ' + esc(t.album) : ''}</div>
      </div>
      ${albumCell}
      <div class="t-dur">${fmtTime(t.duration)}</div>
      <div class="t-actions">${actionBtn}<button class="icon-btn t-fav ${t.favorite ? 'on' : ''}" data-act="fav-track" data-key="${esc(t.key)}" title="${t.favorite ? T('取消收藏') : T('收藏')}">${ICON.heart}</button></div>
    </div>`;
  }

  function playlistCard(p) {
    const lead = p.kind === 'album' ? T('专辑') : (p.creator || '');
    const kindWord = p.kind === 'album' ? T('专辑') : T('歌单');
    const favTitle = p.favorite ? T('取消收藏{kind}', { kind: kindWord }) : T('收藏{kind}', { kind: kindWord });
    return `<div class="pl-card" data-act="open-playlist" data-key="${esc(p.key)}">
      ${coverHtml(p.cover || coverFromTracks(p.tracks), p.kind === 'album' ? '◉' : '♫')}
      <button class="icon-btn pl-fav ${p.favorite ? 'on' : ''}" data-act="fav-playlist" data-key="${esc(p.key)}" title="${favTitle}">${ICON.heart}</button>
      <div class="pl-name" title="${esc(p.name)}">${esc(p.name)}</div>
      <div class="pl-sub">${esc(lead)}${p.track_count ? (lead ? ' · ' : '') + T('{n} 首', { n: p.track_count }) : ''}${offlineInfo(p.key) ? ' · ' + T('已离线') : ''}</div>
    </div>`;
  }

  function pagerHtml() {
    const s = S.search;
    if (s.loading || s.error) return '';
    const count = s.type === 'tracks' ? s.tracks.length : s.playlists.length;
    const cur = s.page || 1;
    if (!count && cur <= 1) return '';
    // 单页最多列出 7 个页码按钮，超过时折叠中间页码
    const last = s.hasMore ? cur + 1 : cur;
    const nums = [];
    if (last <= 7) {
      for (let p = 1; p <= last; p++) nums.push(p);
    } else {
      nums.push(1);
      if (cur - 2 > 2) nums.push('…');
      for (let p = Math.max(2, cur - 2); p <= Math.min(last, cur + 2); p++) nums.push(p);
      if (last > cur + 2) nums.push('…');
    }
    const numHtml = nums.map((p) => p === '…'
      ? '<span class="pg-dots">…</span>'
      : `<button class="pg-btn num ${p === cur ? 'on' : ''}" data-act="page" data-page="${p}">${p}</button>`).join('');
    return `<div class="pager">
      <button class="pg-btn" data-act="page" data-page="${cur - 1}" ${cur <= 1 ? 'disabled' : ''}>${T('‹ 上一页')}</button>
      ${numHtml}
      <button class="pg-btn" data-act="page" data-page="${cur + 1}" ${s.hasMore ? '' : 'disabled'}>${T('下一页 ›')}</button>
      <span class="pg-hint">${T('第 {page} 页', { page: cur })}${s.hasMore ? '' : T(' · 已到底')}</span>
    </div>`;
  }

  // ---------- 共享歌单（Yao 网络在线节点的公开列表） ----------

  function sharedCard(p) {
    const owner = p.owner_name || p.owner_id || T('未知节点');
    const count = T('{n} 首', { n: p.track_count || 0 });
    const tip = [p.name, owner, (p.preview || []).join(' / ')].filter(Boolean).join(' · ');
    return `<div class="pl-card" data-act="open-shared" data-node="${esc(p.owner_id)}" data-id="${esc(p.id)}" title="${esc(tip)}">
      ${coverHtml(p.cover || coverFromTracks(p.tracks), '♫')}
      <div class="pl-name">${esc(p.name)}</div>
      <div class="pl-sub shared-sub">
        <div class="shared-owner" title="${esc(T('节点 ID：{owner}', { owner }))}">${esc(owner)}</div>
        <div class="shared-count">${esc(count)}</div>
      </div>
    </div>`;
  }

  function sharedPagerHtml() {
    const s = S.shared;
    if (s.error && !(s.allItems || []).length) return '';
    const cur = s.page || 1;
    const total = (s.allItems || []).length;
    if (!total && cur <= 1) return '';
    const last = Math.max(1, Math.ceil(total / s.pageSize));
    const nums = [];
    if (last <= 7) {
      for (let p = 1; p <= last; p++) nums.push(p);
    } else {
      nums.push(1);
      if (cur - 2 > 2) nums.push('…');
      for (let p = Math.max(2, cur - 2); p <= Math.min(last, cur + 2); p++) nums.push(p);
      if (last > cur + 2) nums.push('…');
    }
    const numHtml = nums.map((p) => p === '…'
      ? '<span class="pg-dots">…</span>'
      : `<button class="pg-btn num ${p === cur ? 'on' : ''}" data-act="shared-page" data-page="${p}">${p}</button>`).join('');
    return `<div class="pager">
      <button class="pg-btn" data-act="shared-page" data-page="${cur - 1}" ${cur <= 1 ? 'disabled' : ''}>${T('‹ 上一页')}</button>
      ${numHtml}
      <button class="pg-btn" data-act="shared-page" data-page="${cur + 1}" ${s.hasMore ? '' : 'disabled'}>${T('下一页 ›')}</button>
      <span class="pg-hint">${T('第 {page} 页 / 共 {total} 个', { page: cur, total: s.total || 0 })}${!s.streaming && !s.hasMore ? T(' · 已到底') : ''}</span>
    </div>`;
  }

  function sharedBodyHtml() {
    const s = S.shared;
    const allCount = (s.allItems || []).length;
    if (!s.p2p) {
      return `<div class="empty">${T('P2P 节点未启用，无法查看在线节点共享的歌单')}</div>`;
    }
    if (s.node && !allCount && !s.loading && !s.error) {
      return `<div class="empty">${T('这个节点还没有分享公开歌单')}</div>`;
    }
    if (s.loading && !allCount) {
      return `<div class="empty">${T('正在汇总在线节点的共享歌单…')}</div>`;
    }
    if (s.error && !allCount) {
      return `<div class="empty err">${esc(s.error)}</div>`;
    }
    if (allCount) {
      const grid = s.items.length
        ? `<div class="pl-grid">${s.items.map(sharedCard).join('')}</div>`
        : `<div class="empty">${T('正在汇总在线节点的共享歌单…')}</div>`;
      const note = s.streaming
        ? `<div class="shared-streaming">${T('已加载 {n} 个歌单，正在等待其他节点…', { n: allCount })}</div>`
        : '';
      return `${grid}${note}${sharedPagerHtml()}`;
    }
    if (s.q) {
      return `<div class="empty">${T('没有找到匹配「{q}」的共享歌单，换个关键词试试', { q: esc(s.q) })}</div>${s.page > 1 ? sharedPagerHtml() : ''}`;
    }
    return `<div class="empty">${T('还没有在线节点分享歌单。让对方节点保持在线并在「节点」页连接成功；你自己的「我的歌单」也会自动共享出去')}</div>${s.page > 1 ? sharedPagerHtml() : ''}`;
  }

  function tplShared() {
    const s = S.shared;
    const tab = s.tab === 'heat' ? 'heat' : (s.tab === 'now' ? 'now' : 'playlists');
    const tabs = [['playlists', '在线歌单'], ['now', '正在听'], ['heat', '网络热门曲目']].map(([id, label]) =>
      `<button class="tab ${tab === id ? 'on' : ''}" data-act="shared-tab" data-id="${id}">${T(label)}</button>`
    ).join('');
    let sub;
    if (tab === 'heat') sub = T('近 7 天在线节点 P2P 取用情况汇总的热门曲目');
    else if (tab === 'now') sub = T('在线节点当前正在播放的歌曲；左键可播放，右键可进入该节点的共享歌单 · {n} 个在线节点', { n: s.online || 0 });
    else if (s.node) sub = T('仅显示节点 {node} 分享的歌单 · {n} 个在线节点', { node: s.node, n: s.online || 0 });
    else sub = T('汇总在线节点公开的「我的歌单」；你自己的歌单也会自动共享给其它节点 · {n} 个在线节点', { n: s.online || 0 });
    const nodeChip = tab === 'playlists' && s.node
      ? `<div class="shared-node-chip">
          <span>${T('仅看节点')} <code title="${esc(s.node)}">${esc(s.node)}</code></span>
          <button class="icon-btn" data-act="shared-clear-node" title="${T('显示全部节点')}">${ICON.close}</button>
        </div>`
      : '';
    const searchBar = tab === 'playlists'
      ? `<div class="search-bar" style="margin-top:14px">
          <input id="shared-q" placeholder="${T('搜索共享歌单、节点或歌单里的歌曲')}" value="${esc(s.q)}" autocomplete="off" spellcheck="false">
          <button class="btn primary" data-act="shared-search">${T('搜索')}</button>
          <button class="btn" data-act="shared-refresh" title="${T('重新拉取所有在线节点的共享歌单')}">${T('刷新')}</button>
        </div>${nodeChip}`
      : '';
    const body = tab === 'heat' ? heatCardHtml() : (tab === 'now' ? nowCardHtml() : sharedBodyHtml());
    return `
      <div class="view-head">
        <h1 class="view-title">${T('共享歌单')}</h1>
        <div class="view-sub">${sub}</div>
        <div class="opts-row" style="margin-top:14px"><div class="tabs">${tabs}</div></div>
        ${searchBar}
      </div>
      <div class="view-body">${body}</div>`;
  }

  function tplSharedDetail() {
    const d = S.sharedDetail;
    const back = `<button class="back-link" data-act="back-shared">${T('← 返回共享歌单')}</button>`;
    if (!d) return back;
    if (d.loading || !d.playlist) {
      const msg = d.error ? `<div class="empty err">${esc(d.error)}</div>` : `<div class="empty">${T('正在读取共享歌单…')}</div>`;
      return `${back}${msg}`;
    }
    const p = d.playlist;
    const owner = p.owner_name || T('未知节点');
    const actions = `
      <div class="pl-actions">
        <button class="btn primary" data-act="play-shared" ${d.tracks.length ? '' : 'disabled'}>${ICON.play.replace('<svg', '<svg width="14" height="14"')} ${T('播放全部')}</button>
        <button class="btn" data-act="import-shared" data-node="${esc(d.node)}" data-id="${esc(d.id)}" ${d.tracks.length ? '' : 'disabled'}>${ICON.plus.replace('<svg', '<svg width="14" height="14"')} ${T('导入到我的歌单')}</button>
        <button class="btn ghost" data-act="refresh-shared" data-node="${esc(d.node)}" data-id="${esc(d.id)}">${T('刷新')}</button>
      </div>`;
    let body;
    if (d.error) body = `<div class="empty err">${esc(d.error)}</div>`;
    else if (!d.tracks.length) body = `<div class="empty">${T('这个共享歌单里没有歌曲')}</div>`;
    else body = `<div class="track-list">${d.tracks.map((t, i) => trackRow(t, i, 'shared')).join('')}</div>`;
    return `
      ${back}
      <div class="pl-hero">
        ${coverHtml(p.cover || coverFromTracks(d.tracks), '♫', coverFromTracks(d.tracks))}
        <div class="pl-hero-info">
          <div class="eyebrow">${T('共享歌单')}</div>
          <h2>${esc(p.name)}</h2>
          <div class="sub">${T('来自节点「{owner}」 · {n} 首', { owner: esc(owner), n: d.tracks.length })}${p.updated_at ? T(' · 更新于 {time}', { time: fmtWhen(p.updated_at) }) : ''}</div>
          ${actions}
        </div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  // ---------- 电台 ----------

  function radioGlyph(st) {
    if (!st) return T('台');
    if (st.glyph) return st.glyph;
    const m = String(st.name || '').match(/[\u4e00-\u9fff]/);
    return m ? m[0] : (String(st.name || T('电台'))[0] || T('台'));
  }

  function radioMeta(st) {
    return [st.source, st.freq, st.category].filter(Boolean).join(' · ');
  }

  function radioCard(st) {
    const cur = S.current && S.current.kind === 'radio' && S.current.stationId === st.id;
    const state = cur
      ? `<span class="eq ${S.playing ? '' : 'paused'}"><i></i><i></i><i></i></span>`
      : ICON.play;
    return `<button type="button" class="radio-card${cur ? ' playing' : ''}${cur && !S.playing ? ' paused' : ''}" data-act="radio-play" data-id="${esc(st.id)}" title="${esc(st.desc || st.name)}">
      <span class="radio-logo">${esc(radioGlyph(st))}</span>
      <span class="radio-main">
        <span class="radio-name">${esc(st.name)}</span>
        <span class="radio-meta">${esc(radioMeta(st))}</span>
      </span>
      <span class="radio-state">${state}</span>
    </button>`;
  }

  function radioFiltered() {
    const r = S.radio;
    const q = (r.q || '').trim().toLowerCase();
    const words = q ? q.split(/\s+/) : [];
    return (r.stations || []).filter((st) => {
      if (r.cat && r.cat !== '全部' && st.category !== r.cat) return false;
      if (r.source && st.source !== r.source) return false;
      if (!words.length) return true;
      const hay = [st.name, st.freq, st.region, st.source, st.category, st.desc].filter(Boolean).join(' ').toLowerCase();
      return words.every((w) => hay.includes(w));
    });
  }

  function radioListHtml() {
    const list = radioFiltered();
    if (!list.length) return `<div class="empty">${T('没有找到匹配的电台，换个关键词或筛选条件试试')}</div>`;
    return `<div class="radio-grid">${list.map(radioCard).join('')}</div>`;
  }

  function renderRadioList() {
    const box = $('#radio-list');
    if (!box) return;
    box.innerHTML = radioListHtml();
  }

  function tplRadio() {
    const r = S.radio;
    if (!r.loaded && r.loading) {
      return `
        <div class="view-head">
          <h1 class="view-title">${T('电台')}</h1>
          <div class="view-sub">${T('国内广播直播')}</div>
        </div>
        <div class="empty">${T('正在加载电台列表…')}</div>`;
    }
    if (!r.loaded && r.error) {
      return `
        <div class="view-head">
          <h1 class="view-title">${T('电台')}</h1>
          <div class="view-sub">${T('国内广播直播')}</div>
        </div>
        <div class="empty err">${esc(r.error)} <button class="btn" data-act="radio-reload" style="margin-left:10px">${T('重试')}</button></div>`;
    }
    const cats = ['全部'].concat(r.categories || []);
    const catChips = cats.map((c) => `<button type="button" class="chip ${r.cat === c ? 'on' : ''}" data-act="radio-cat" data-cat="${esc(c)}">${esc(c === '全部' ? T('全部') : T(c))}</button>`).join('');
    const srcOptions = [{ value: '', label: T('全部广播源') }].concat((r.sources || []).map((s) => ({
      value: s,
      label: `${s}（${r.stations.filter((st) => st.source === s).length}）`,
    })));
    const sourceDd = ddHtml({ name: 'radio-source', options: srcOptions, value: r.source || '', cls: 'radio-dd', title: T('按广播源筛选'), ariaLabel: T('按广播源筛选') });
    return `
      <div class="view-head">
        <h1 class="view-title">${T('电台')}</h1>
        <div class="view-sub">${T('国内广播直播 · 内置 {stations} 个电台 / {sources} 个广播源 · 点击电台即可收听', { stations: r.stations.length, sources: r.sources.length })}</div>
        <div class="search-bar" style="margin-top:14px">
          <input id="radio-q" placeholder="${T('搜索电台、频率、地区或类型（如 上海、交通、FM93）')}" value="${esc(r.q)}" autocomplete="off" spellcheck="false">
          ${sourceDd}
        </div>
        <div class="opts-row">
          <div class="chips" id="radio-cats">${catChips}</div>
        </div>
      </div>
      <div class="view-body" id="radio-list">${radioListHtml()}</div>`;
  }

  async function loadRadio(force) {
    const r = S.radio;
    if (r.loading) return;
    if (r.loaded && !force) return;
    r.loading = true;
    r.error = '';
    if (S.view === 'radio') renderView();
    try {
      const d = await api('GET', '/api/radio/stations');
      r.stations = (d && d.stations) || [];
      r.sources = (d && d.sources) || [];
      r.categories = (d && d.categories) || [];
      r.loaded = true;
    } catch (e) {
      r.error = (e && e.message) || T('电台歌单加载失败');
    }
    r.loading = false;
    if (S.view === 'radio') renderView();
  }

  function tplSearch() {
    const s = S.search;
    const searchBar = `<div class="search-bar">
      <input id="q" placeholder="${T('搜索歌曲、歌手、歌单')}" value="${esc(s.q)}" autocomplete="off" spellcheck="false">
      <button class="btn primary" data-act="search">${T('搜索')}</button>
    </div>`;
    // 未执行搜索时，搜索页直接展示收藏歌曲/歌单相关歌手的动态汇总；搜索后显示单曲/歌单结果。
    const dynamic = !(s.searched && String(s.q || '').trim());
    if (dynamic) {
      return `<div class="view-head">${searchBar}</div>${tplFeedBody()}`;
    }
    const tabs = [['tracks', '单曲'], ['playlists', '歌单']].map(([id, label]) =>
      `<button class="tab ${s.type === id ? 'on' : ''}" data-act="stype" data-id="${id}">${T(label)}</button>`
    ).join('');
    let body;
    if (s.loading) {
      body = `<div class="empty">${s.page > 1 ? T('正在加载第 {page} 页…', { page: s.page }) : T('正在搜索「{q}」…', { q: esc(s.q) })}</div>`;
    } else if (s.error) {
      body = `<div class="empty err">${esc(s.error)}</div>`;
    } else if (s.type === 'tracks') {
      body = s.tracks.length
        ? `<div class="track-list">${s.tracks.map((t, i) => trackRow(t, i, 'search')).join('')}</div>${pagerHtml()}`
        : `<div class="empty">${s.searched ? (s.page > 1 ? T('这一页没有更多结果了') : T('没有找到相关歌曲，换个关键词试试')) : T('输入关键词，搜索歌曲、歌手')}</div>${s.page > 1 ? pagerHtml() : ''}`;
    } else {
      body = s.playlists.length
        ? `<div class="pl-grid">${s.playlists.map(playlistCard).join('')}</div>${pagerHtml()}`
        : `<div class="empty">${s.searched ? (s.page > 1 ? T('这一页没有更多结果了') : T('没有找到相关歌单')) : T('输入关键词，搜索歌单')}</div>${s.page > 1 ? pagerHtml() : ''}`;
    }
    return `
      <div class="view-head">
        ${searchBar}
        <div class="opts-row">
          <div class="tabs">${tabs}</div>
        </div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  function tplPlaylist() {
    const pv = S.playlistView;
    if (!pv) return tplSearch();
    const p = pv.playlist || {};
    const isAlbum = p.kind === 'album';
    const kindLabel = isAlbum ? T('专辑') : T('歌单');
    const backToSearch = !S.playlistFrom || S.playlistFrom === 'search';
    const head = backToSearch
      ? `<button class="back-link" data-act="back-search">${T('← 返回搜索')}</button>`
      : `<button class="back-link" data-act="back-lists">${T('← 返回歌单')}</button>`;
    if (!p.key) {
      const msg = pv.loading ? `<div class="empty">${T('正在查找专辑「{name}」…', { name: esc(p.name || '') })}</div>` : `<div class="empty err">${esc(pv.error || T('专辑加载失败'))}</div>`;
      return `${head}${msg}`;
    }
    const actions = `
      <div class="pl-actions">
        <button class="btn primary" data-act="play-playlist" ${pv.tracks.length ? '' : 'disabled'}>${ICON.play.replace('<svg', '<svg width="14" height="14"')} ${T('播放全部')}</button>
        ${offlineActionBtn(p.key, 'playlist')}
        <button class="btn ${p.favorite ? 'on' : ''}" data-act="fav-playlist" data-key="${esc(p.key)}">${ICON.heart.replace('<svg', '<svg width="14" height="14"')} ${p.favorite ? T('已收藏{kind}', { kind: kindLabel }) : T('收藏{kind}', { kind: kindLabel })}</button>
        ${seedWhitelistBtn(p.key, 'playlist')}
        <button class="btn" data-act="save-playlist-as-list" data-key="${esc(p.key)}" title="${T('把整张{kind}的歌存进「我的歌单」', { kind: kindLabel })}">${ICON.plus.replace('<svg', '<svg width="14" height="14"')} ${isAlbum ? T('专辑收藏为歌单') : T('收藏为歌单')}</button>
        <button class="btn ghost" data-act="refresh-playlist">${T('刷新{kind}', { kind: kindLabel })}</button>
      </div>`;
    let body;
    if (pv.loading) body = `<div class="empty">${T('正在读取{kind}…', { kind: kindLabel })}</div>`;
    else if (pv.error) body = `<div class="empty err">${esc(pv.error)}</div>`;
    else if (!pv.tracks.length) body = `<div class="empty">${T('这个{kind}里没有可播放的歌曲', { kind: kindLabel })}</div>`;
    else body = `<div class="track-list">${pv.tracks.map((t, i) => trackRow(t, i, 'playlist')).join('')}</div>`;
    return `
      ${head}
      <div class="pl-hero">
        ${coverHtml(p.cover || coverFromTracks(pv.tracks), isAlbum ? '◉' : '♫', coverFromTracks(pv.tracks))}
        <div class="pl-hero-info">
          <div class="eyebrow">${kindLabel}</div>
          <h2>${esc(p.name)}</h2>
          <div class="sub">${esc(p.creator || T('未知创建者'))} · ${T('{n} 首', { n: pv.tracks.length || p.track_count || 0 })}</div>
          ${p.description ? `<div class="desc">${esc(p.description)}</div>` : ''}
          ${actions}
        </div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  // ---------- 我的歌单（本机自建歌单） ----------

  function listCard(p) {
    return `<div class="pl-card" data-act="open-list" data-key="${esc(p.key)}">
      ${coverHtml(p.cover || coverFromTracks(p.tracks), '☰')}
      <div class="pl-name" title="${esc(p.name)}">${esc(p.name)}</div>
      <div class="pl-sub">${T('{n} 首', { n: p.track_count || 0 })}${p.source_key ? ' · ' + T('来自歌单') : ''}${offlineInfo(p.key) ? ' · ' + T('已离线') : ''}</div>
    </div>`;
  }

  const IMPORT_PLATFORMS = [
    { id: 'netease', name: '网易云音乐' },
    { id: 'qq', name: 'QQ音乐' },
    { id: 'kugou', name: '酷狗音乐' },
    { id: 'kuwo', name: '酷我音乐' },
    { id: 'migu', name: '咪咕音乐' },
    { id: 'joox', name: 'JOOX' },
    { id: 'audius', name: 'Audius' },
  ];

  function tplLists() {
    const L = S.lists;
    const F = S.favorites;
    const loadingFirst = (L.loading && !L.items.length) || (F.loading && !F.tracks.length && !F.playlists.length);
    // 我的歌单
    let listsHtml;
    if (L.loading && !L.items.length) listsHtml = `<div class="sec-empty">${T('读取中…')}</div>`;
    else if (!L.items.length) listsHtml = `<div class="sec-empty">${T('还没有自建歌单。点右上角「导入歌单」粘贴音乐平台的歌单分享链接，也可以新建空白歌单')}</div>`;
    else listsHtml = `<div class="pl-grid">${L.items.map(listCard).join('')}</div>`;
    // 收藏的歌曲（合并在歌单页内）
    let favTracksHtml;
    if (F.loading && !F.tracks.length) favTracksHtml = `<div class="sec-empty">${T('读取中…')}</div>`;
    else if (!F.tracks.length) favTracksHtml = `<div class="sec-empty">${T('还没有收藏歌曲，在任意歌曲右侧点 ♥ 即可收藏')}</div>`;
    else favTracksHtml = `<div class="track-list">${F.tracks.map((t, i) => trackRow(t, i, 'fav')).join('')}</div>`;
    // 收藏的歌单
    let favPlsHtml;
    if (F.loading && !F.playlists.length) favPlsHtml = `<div class="sec-empty">${T('读取中…')}</div>`;
    else if (!F.playlists.length) favPlsHtml = `<div class="sec-empty">${T('还没有收藏歌单，在歌单里点 ♥ 收藏歌单')}</div>`;
    else favPlsHtml = `<div class="pl-grid">${F.playlists.map(playlistCard).join('')}</div>`;
    return `
      <div class="view-head">
        <div class="opts-row" style="margin-top:0">
          <h1 class="view-title" style="margin:0">${T('歌单')}</h1>
          <div style="display:flex;gap:8px;align-items:center">
            <button class="btn primary" data-act="new-list">${T('＋ 新建歌单')}</button>
            <button class="btn" data-act="import-playlist">${T('导入歌单')}</button>
          </div>
        </div>
      </div>
      ${offlineTaskCardHtml()}
      ${loadingFirst && !L.items.length && !F.tracks.length && !F.playlists.length ? `<div class="view-body"><div class="empty">${T('读取中…')}</div></div>` : `<div class="view-body">
        <section class="list-sec">
          <div class="sec-head"><h3 title="${T('你的歌单会自动发布到 Yao 网络，在线节点可在「共享歌单」里搜索到')}">${T('我的歌单')}</h3><span class="muted">${T('{n} 个', { n: L.items.length })}</span></div>
          ${listsHtml}
        </section>
        <section class="list-sec">
          <div class="sec-head">
            <h3>${T('收藏的歌曲')} <span class="muted">${T('{n} 首', { n: F.tracks.length })}</span></h3>
            <button class="btn sm" data-act="play-favsongs" ${F.tracks.length ? '' : 'disabled'}>${ICON.play.replace('<svg', '<svg width="12" height="12"')} ${T('播放全部')}</button>
          </div>
          ${favTracksHtml}
        </section>
        <section class="list-sec">
          <div class="sec-head"><h3>${T('收藏的歌单')}</h3><span class="muted">${T('{n} 个', { n: F.playlists.length })}</span></div>
          ${favPlsHtml}
        </section>
      </div>`}`;
  }

  function tplListView() {
    const lv = S.listView;
    const back = `<button class="back-link" data-act="back-lists">${T('← 返回歌单')}</button>`;
    if (!lv) return back;
    const p = lv.list;
    if (!p) {
      const msg = lv.loading ? `<div class="empty">${T('正在读取歌单…')}</div>` : `<div class="empty err">${esc(lv.error || T('歌单加载失败'))}</div>`;
      return `${back}${msg}`;
    }
    const actions = `
      <div class="pl-actions">
        <button class="btn primary" data-act="play-list" ${lv.tracks.length ? '' : 'disabled'}>${ICON.play.replace('<svg', '<svg width="14" height="14"')} ${T('播放全部')}</button>
        ${offlineActionBtn(p.key, 'list')}
        ${seedWhitelistBtn(p.key, 'list')}
        <button class="btn" data-act="rename-list" data-key="${esc(p.key)}">${T('重命名')}</button>
        <button class="btn ghost" data-act="delete-list" data-key="${esc(p.key)}">${T('删除歌单')}</button>
      </div>`;
    let body;
    if (lv.loading) body = `<div class="empty">${T('正在读取歌单…')}</div>`;
    else if (lv.error) body = `<div class="empty err">${esc(lv.error)}</div>`;
    else if (!lv.tracks.length) body = `<div class="empty">${T('歌单还是空的：在任意歌曲右侧点「＋」即可加入')}</div>`;
    else body = `<div class="track-list">${lv.tracks.map((t, i) => trackRow(t, i, 'list')).join('')}</div>`;
    return `
      ${back}
      <div class="pl-hero">
        ${coverHtml(p.cover || coverFromTracks(lv.tracks), '☰', coverFromTracks(lv.tracks))}
        <div class="pl-hero-info">
          <div class="eyebrow">${T('歌单')}</div>
          <h2>${esc(p.name)}</h2>
          <div class="sub">${T('{n} 首', { n: lv.tracks.length })}${p.source_key ? ' · ' + T('收藏自在线歌单') : ' · ' + T('本机自建')}</div>
          ${actions}
        </div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  function tplHistory() {
    const list = S.history;
    const body = list.length
      ? `<div class="track-list">${list.map((h, i) => trackRow(h.track, i, 'history', fmtWhen(h.played_at))).join('')}</div>`
      : `<div class="empty">${T('还没有播放记录')}</div>`;
    return `
      <div class="view-head">
        <div class="opts-row" style="margin-top:0">
          <h1 class="view-title" style="margin:0">${T('播放历史')}</h1>
          <button class="btn sm ghost" data-act="clear-history" ${list.length ? '' : 'disabled'}>${T('清空历史')}</button>
        </div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  function feedTimeKey(raw) {
    const s = String(raw || '').trim();
    if (!s) return 0;
    const now = Date.now();
    let m;
    if (s === '刚刚') return now;
    if ((m = s.match(/^(\d+)\s*分钟前/))) return now - Number(m[1]) * 60000;
    if ((m = s.match(/^(\d+)\s*小时前/))) return now - Number(m[1]) * 3600000;
    if (s.startsWith('昨天')) return now - 86400000;
    if (s.startsWith('前天')) return now - 2 * 86400000;
    if ((m = s.match(/^(\d+)\s*天前/))) return now - Number(m[1]) * 86400000;
    if ((m = s.match(/^(\d+)\s*周前/))) return now - Number(m[1]) * 7 * 86400000;
    if ((m = s.match(/^(\d{4})[-年](\d{1,2})[-月](\d{1,2})/))) return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])).getTime();
    if ((m = s.match(/^(\d{1,2})[-月](\d{1,2})/))) {
      const d = new Date(new Date().getFullYear(), Number(m[1]) - 1, Number(m[2]));
      if (d.getTime() > now + 86400000) d.setFullYear(d.getFullYear() - 1);
      return d.getTime();
    }
    return 0;
  }

  function feedCollections() {
    const d = S.feed.data || {};
    const artists = Array.isArray(d.artists) ? d.artists : [];
    const news = [];
    const releases = [];
    artists.forEach((a) => {
      const name = a.name || a.artist || '';
      const avatar = a.avatar || '';
      (a.news || []).forEach((n) => {
        news.push({ ...n, artist: name, avatar, _ts: feedTimeKey(n.time), _ord: news.length });
      });
      (a.releases || []).forEach((r) => {
        releases.push({ ...r, artist: name, avatar });
      });
    });
    const newsRank = (n) => (n && (n.kind === 'event' || n.kind === 'notice') ? 1 : 0);
    news.sort((x, y) => {
      const rx = newsRank(x), ry = newsRank(y);
      if (rx !== ry) return rx - ry;
      if (rx === 1) {
        const d = String(x.date || '').localeCompare(String(y.date || ''));
        if (d) return d;
        return x._ord - y._ord;
      }
      return (y._ts - x._ts) || (x._ord - y._ord);
    });
    releases.sort((x, y) => String(y.date || '').localeCompare(String(x.date || '')));
    return { artists, news, releases };
  }

  function feedArtistBtn(name, avatar) {
    const av = avatar
      ? `<img class="feed-avatar" src="${esc(avatar)}" alt="" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.style.visibility='hidden'">`
      : `<span class="feed-avatar ph">♪</span>`;
    return `<button type="button" class="feed-artist" data-act="feed-artist" data-artist="${esc(name)}" title="${esc(T('作者动态'))}">${av}<span>${esc(name)}</span></button>`;
  }

  function feedVisible() {
    if (S.view === 'feed') return true;
    if (S.view !== 'search') return false;
    const s = S.search;
    return !(s.searched && String(s.q || '').trim());
  }

  function feedRowKey(name) {
    return String(name || '').trim().toLowerCase();
  }

  function feedArtistContentSig(a) {
    const pick = (arr, keys) => (Array.isArray(arr) ? arr : []).map((it) => keys.map((k) => (it && it[k] != null ? it[k] : '')));
    return JSON.stringify([
      pick(a && a.news, ['title', 'url', 'source', 'time', 'summary', 'kind', 'date', 'end_date']),
      pick(a && a.releases, ['title', 'url', 'cover', 'date', 'tracks']),
    ]);
  }

  function mergeFeedArtists(list) {
    if (!Array.isArray(list) || !list.length) return false;
    const F = S.feed;
    if (!F.data) F.data = { artists: [], total_artists: 0, total_news: 0, total_releases: 0, updated_at: 0, partial: false, refreshed_at: 0 };
    if (!Array.isArray(F.data.artists)) F.data.artists = [];
    const arr = F.data.artists;
    let changed = false;
    for (const item of list) {
      if (!item) continue;
      const key = feedRowKey(item.name);
      const idx = arr.findIndex((a) => feedRowKey(a && a.name) === key);
      if (idx >= 0) {
        // 内容没有新增/变化就跳过，避免前端做无意义的刷新。
        if (feedArtistContentSig(arr[idx]) === feedArtistContentSig(item)) continue;
        arr[idx] = item;
        changed = true;
      } else {
        arr.push(item);
        changed = true;
      }
    }
    if (!changed) return false;
    let news = 0, releases = 0, maxUpdated = 0, partial = false;
    for (const a of arr) {
      news += Array.isArray(a.news) ? a.news.length : 0;
      releases += Array.isArray(a.releases) ? a.releases.length : 0;
      if ((a.updated_at || 0) > maxUpdated) maxUpdated = a.updated_at;
      if (a.partial) partial = true;
    }
    F.data.total_artists = arr.length;
    F.data.total_news = news;
    F.data.total_releases = releases;
    F.data.updated_at = maxUpdated;
    F.data.partial = partial;
    return true;
  }

  function scheduleFeedWarmPoll() {
    const F = S.feed;
    if (F.warmTimer) { clearTimeout(F.warmTimer); F.warmTimer = null; }
    if (F.warmPolls >= 50) return;
    F.warmPolls += 1;
    F.warmTimer = setTimeout(() => { F.warmTimer = null; loadFeed(false); }, 3000);
  }

  function renderFeedKeepFocus() {
    const ae = document.activeElement;
    const keepQ = !!(ae && ae.id === 'q');
    const pos = keepQ ? ae.selectionStart : null;
    renderViewKeepScroll();
    if (keepQ) {
      const q = $('#q');
      if (q) {
        q.focus();
        if (typeof pos === 'number') { try { q.setSelectionRange(pos, pos); } catch (_) { /* ignore */ } }
      }
    }
  }

  function feedNewsKey(n) {
    return 'n|' + (n.url || '') + '|' + (n.title || '') + '|' + (n.artist || '') + '|' + (n.kind || '') + '|' + (n.date || '') + '|' + (n.end_date || '');
  }

  function feedKindBadge(n) {
    const kind = n && n.kind;
    if (kind === 'event') return `<span class="feed-kind-badge kind-event">${esc(T('演出'))}</span>`;
    if (kind === 'notice') return `<span class="feed-kind-badge kind-notice">${esc(T('批文'))}</span>`;
    if (kind === 'event_news') return `<span class="feed-kind-badge kind-event-news">${esc(T('演出'))}</span>`;
    return '';
  }

  function feedReleaseKey(r) {
    return 'r|' + (r.url || '') + '|' + (r.title || '') + '|' + (r.date || '') + '|' + (r.artist || '');
  }

  function feedNewsItemHtml(n) {
    const meta = [n.source, n.time].filter(Boolean).map((x) => esc(x)).join(' · ');
    return `<div class="feed-item feed-news-item" data-feed-key="${esc(feedNewsKey(n))}">
      <div class="feed-item-head">${feedArtistBtn(n.artist, n.avatar)}${meta ? `<span class="feed-item-meta">${meta}</span>` : ''}</div>
      <button type="button" class="feed-item-main" data-act="feed-open-url" data-url="${esc(n.url)}" title="${esc(n.url)}">
        <span class="feed-item-title">${feedKindBadge(n)}${esc(n.title)}</span>
        ${n.summary ? `<span class="feed-item-summary">${esc(n.summary)}</span>` : ''}
      </button>
    </div>`;
  }

  function feedReleaseItemHtml(r) {
    const cover = r.cover
      ? `<span class="feed-release-cover"><img src="${esc(r.cover)}" alt="" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.remove()"></span>`
      : `<span class="feed-release-cover ph">♪</span>`;
    const sub = [r.date, r.tracks ? T('{n} 首', { n: r.tracks }) : ''].filter(Boolean).join(' · ');
    return `<div class="feed-item feed-release-item" data-feed-key="${esc(feedReleaseKey(r))}">
      <div class="feed-item-head">${feedArtistBtn(r.artist, r.avatar)}</div>
      <button type="button" class="feed-item-main feed-release-main" data-act="feed-open-url" data-url="${esc(r.url)}" title="${esc(r.url)}">
        ${cover}<span class="feed-release-meta"><span class="feed-item-title">${esc(r.title)}</span>${sub ? `<span class="feed-item-sub">${esc(sub)}</span>` : ''}</span>
      </button>
    </div>`;
  }

  function tplFeedBody() {
    const F = S.feed;
    const d = F.data;
    const refreshBusy = F.loading || F.refreshing || F.streaming || (d && d.warming);
    const refreshBtn = `<button class="btn sm" data-act="feed-refresh"${refreshBusy ? ' disabled' : ''}>${F.refreshing ? T('刷新中…') : T('刷新')}</button>`;
    const loadingHtml = `<div class="view-body"><div class="empty">${T('正在汇总收藏歌曲与歌单中所有歌手的近期动态…')}</div></div>`;
    if (F.loading && !d) return loadingHtml;
    if (F.error && !d) return `<div class="view-body"><div class="empty err">${esc(F.error)}<div style="margin-top:14px"><button class="btn" data-act="feed-refresh">${T('重试')}</button></div></div></div>`;
    if (!d) return loadingHtml;
    const { artists, news, releases } = feedCollections();
    if (!artists.length) {
      if (F.loading || F.streaming) return loadingHtml;
      return `<div class="view-body"><div class="empty">${esc(d.warming ? T('正在后台预热动态，稍后会自动更新…') : T('收藏歌曲或歌单后，这里会汇总其中所有歌手的近期动态'))}</div></div>`;
    }
    const updated = d.updated_at ? T(' · 更新于 {time}', { time: fmtWhen(d.updated_at * 1000) }) : '';
    const shared = d.peers_shared ? esc(T('含 {n} 个在线节点共享', { n: d.peers_shared })) : '';
    const tab = F.tab || 'all';
    const tabBtn = (id, label) => `<button class="chip ${tab === id ? 'on' : ''}" data-act="feed-tab" data-tab="${id}">${T(label)}</button>`;
    const stats = `<div class="feed-bar">
      <div class="feed-stats"><span data-feed-stats>${esc(T('{n} 位歌手 · {m} 条资讯 · {k} 张作品', { n: artists.length, m: news.length, k: releases.length }))}</span><span class="feed-updating" data-feed-updating${F.streaming ? '' : ' hidden'}>${F.streaming ? T('正在逐条更新…') : ''}</span><span class="feed-shared" data-feed-shared title="${esc(T('本次汇总合并了其他在线节点缓存的歌手动态'))}"${shared ? '' : ' hidden'}>${shared}</span><span class="feed-updated" data-feed-updated${updated ? '' : ' hidden'}>${updated ? esc(updated) : ''}</span></div>
      <div class="feed-actions"><div class="chips feed-tabs">${tabBtn('all', '全部')}${tabBtn('news', '资讯')}${tabBtn('releases', '作品')}</div>${refreshBtn}</div>
    </div>`;
    const warn = d.warming ? `<div class="feed-warm">${T('正在后台预热动态，稍后会自动更新…')}</div>` : '';
    let sections = '';
    if (tab !== 'releases') {
      const shown = news.slice(0, F.newsLimit);
      const rows = shown.map(feedNewsItemHtml).join('');
      const more = news.length > F.newsLimit ? `<button class="btn sm ghost feed-more" data-act="feed-more-news" data-feed-more="news">${esc(T('显示更多（还有 {n} 条）', { n: news.length - F.newsLimit }))}</button>` : '';
      sections += `<section class="list-sec feed-sec" data-feed-sec="news"><div class="sec-head"><h3>${T('近期资讯')} <span class="muted" data-feed-count="news">${news.length}</span></h3></div>${rows ? `<div class="feed-list" data-feed-list="news">${rows}</div>` : `<div class="sec-empty" data-feed-empty="news">${T('暂未找到近期相关资讯')}</div>`}${more}</section>`;
    }
    if (tab !== 'news') {
      const shown = releases.slice(0, F.releaseLimit);
      const rows = shown.map(feedReleaseItemHtml).join('');
      const more = releases.length > F.releaseLimit ? `<button class="btn sm ghost feed-more" data-act="feed-more-releases" data-feed-more="releases">${esc(T('显示更多（还有 {n} 条）', { n: releases.length - F.releaseLimit }))}</button>` : '';
      sections += `<section class="list-sec feed-sec" data-feed-sec="releases"><div class="sec-head"><h3>${T('近期作品')} <span class="muted" data-feed-count="releases">${releases.length}</span></h3><span class="artist-act-hint">${T('来自网易云音乐')}</span></div>${rows ? `<div class="feed-list" data-feed-list="releases">${rows}</div>` : `<div class="sec-empty" data-feed-empty="releases">${T('暂未找到近期作品')}</div>`}${more}</section>`;
    }
    return `<div class="view-body" id="feed-content">${stats}<div data-feed-warn${warn ? '' : ' hidden'}>${warn}</div>${sections}</div>`;
  }

  function createFeedNode(html) {
    const tpl = document.createElement('template');
    tpl.innerHTML = html.trim();
    const node = tpl.content.firstElementChild;
    if (node) node.__feedHtml = html;
    return node;
  }

  function patchFeedSection(root, F, kind, items, remaining, renderItem) {
    const sec = root.querySelector(`[data-feed-sec="${kind}"]`);
    if (!items) return true;
    if (!sec) return items.length === 0;
    const countEl = sec.querySelector(`[data-feed-count="${kind}"]`);
    if (countEl) countEl.textContent = String(items.length + Math.max(0, remaining));
    let moreEl = sec.querySelector(`[data-feed-more="${kind}"]`);
    if (remaining > 0) {
      if (!moreEl) {
        moreEl = document.createElement('button');
        moreEl.className = 'btn sm ghost feed-more';
        moreEl.dataset.act = kind === 'news' ? 'feed-more-news' : 'feed-more-releases';
        moreEl.dataset.feedMore = kind;
        sec.appendChild(moreEl);
      }
      moreEl.textContent = T('显示更多（还有 {n} 条）', { n: remaining });
      moreEl.style.display = '';
    } else if (moreEl) {
      moreEl.style.display = 'none';
    }
    const list = sec.querySelector(`[data-feed-list="${kind}"]`);
    const empty = sec.querySelector(`[data-feed-empty="${kind}"]`);
    if (!list) {
      if (items.length === 0) return true;
      // 之前是空状态，现在有新内容：交回整体渲染一次以建立列表容器。
      return false;
    }
    if (empty && items.length > 0) {
      empty.hidden = true;
    }
    const seenWanted = new Set();
    const wanted = [];
    for (const it of items) {
      const key = kind === 'news' ? feedNewsKey(it) : feedReleaseKey(it);
      if (seenWanted.has(key)) continue;
      seenWanted.add(key);
      wanted.push({ key, html: renderItem(it) });
    }
    const existing = new Map();
    for (const child of Array.from(list.children)) {
      const k = child.dataset && child.dataset.feedKey;
      if (k && !existing.has(k)) existing.set(k, child);
    }
    const used = new Set();
    for (let i = 0; i < wanted.length; i++) {
      const w = wanted[i];
      let node = existing.get(w.key);
      if (node) {
        used.add(w.key);
        if (node.__feedHtml !== w.html) {
          const fresh = createFeedNode(w.html);
          if (fresh) { node.replaceWith(fresh); node = fresh; }
        }
      } else {
        node = createFeedNode(w.html);
        if (!node) continue;
      }
      const at = list.children[i] || null;
      if (at !== node) list.insertBefore(node, at);
    }
    for (const child of Array.from(list.children)) {
      const k = child.dataset && child.dataset.feedKey;
      if (k && !used.has(k)) child.remove();
    }
    return true;
  }

  // 流式更新时只增量修补动态列表与顶部统计，不整体重绘页面，避免滚动条、悬停和图片持续抖动。
  function patchFeedDom() {
    if (!feedVisible()) return false;
    const root = document.getElementById('feed-content');
    const F = S.feed;
    const d = F.data;
    if (!root || !d) return false;
    const { artists, news, releases } = feedCollections();
    if (!artists.length) return false;

    const statsEl = root.querySelector('[data-feed-stats]');
    if (statsEl) statsEl.textContent = T('{n} 位歌手 · {m} 条资讯 · {k} 张作品', { n: artists.length, m: news.length, k: releases.length });
    const updatingEl = root.querySelector('[data-feed-updating]');
    if (updatingEl) {
      updatingEl.textContent = F.streaming ? T('正在逐条更新…') : '';
      updatingEl.hidden = !F.streaming;
    }
    const sharedEl = root.querySelector('[data-feed-shared]');
    if (sharedEl) {
      if (d.peers_shared) {
        sharedEl.textContent = T('含 {n} 个在线节点共享', { n: d.peers_shared });
        sharedEl.hidden = false;
      } else {
        sharedEl.textContent = '';
        sharedEl.hidden = true;
      }
    }
    const updatedEl = root.querySelector('[data-feed-updated]');
    if (updatedEl) {
      if (d.updated_at) {
        updatedEl.textContent = T(' · 更新于 {time}', { time: fmtWhen(d.updated_at * 1000) });
        updatedEl.hidden = false;
      } else {
        updatedEl.textContent = '';
        updatedEl.hidden = true;
      }
    }
    const refreshBtn = root.querySelector('[data-act="feed-refresh"]');
    if (refreshBtn) {
      const busy = F.loading || F.refreshing || F.streaming || !!d.warming;
      refreshBtn.disabled = !!busy;
      refreshBtn.textContent = F.refreshing ? T('刷新中…') : T('刷新');
    }
    const warnEl = root.querySelector('[data-feed-warn]');
    if (warnEl) {
      const warnHtml = d.warming ? `<div class="feed-warm">${T('正在后台预热动态，稍后会自动更新…')}</div>` : '';
      if (warnEl.__feedWarn !== warnHtml) {
        warnEl.innerHTML = warnHtml;
        warnEl.__feedWarn = warnHtml;
      }
      warnEl.hidden = !warnHtml;
    }

    const tab = F.tab || 'all';
    let ok = true;
    const shownNews = tab === 'releases' ? null : news.slice(0, F.newsLimit);
    const showReleases = tab === 'news' ? null : releases.slice(0, F.releaseLimit);
    if (!patchFeedSection(root, F, 'news', shownNews, tab === 'releases' ? 0 : Math.max(0, news.length - F.newsLimit), feedNewsItemHtml)) ok = false;
    if (!patchFeedSection(root, F, 'releases', showReleases, tab === 'news' ? 0 : Math.max(0, releases.length - F.releaseLimit), feedReleaseItemHtml)) ok = false;
    return ok;
  }

  function scheduleFeedPatch(delay = 180) {
    const F = S.feed;
    if (F.patchTimer) return;
    F.patchTimer = setTimeout(() => {
      F.patchTimer = null;
      if (!feedVisible()) return;
      if (!patchFeedDom() && document.getElementById('view')) renderFeedKeepFocus();
    }, delay);
  }

  async function loadFeed(force = false) {
    const F = S.feed;
    if (F.refreshing) return;
    if (!force && (F.loading || F.streaming)) return;
    if (!force && F.data && !F.data.warming && Date.now() - F.loadedAt < 120000) {
      if (feedVisible()) patchFeedDom();
      return;
    }
    if (F.warmTimer) { clearTimeout(F.warmTimer); F.warmTimer = null; }
    if (F.abort) { try { F.abort.abort(); } catch (_) { /* ignore */ } F.abort = null; }
    const seq = ++F.seq;
    if (force) F.refreshing = true;
    else F.loading = true;
    F.streaming = true;
    F.error = '';
    if (feedVisible() && !patchFeedDom()) renderView();
    let gotSnapshot = false;
    const scheduleRender = () => scheduleFeedPatch(180);
    const applySnapshot = (snap) => {
      if (!snap) return;
      F.data = snap;
      F.loadedAt = Date.now();
      F.loading = false;
      gotSnapshot = true;
      if (force) { F.newsLimit = 40; F.releaseLimit = 24; F.warmPolls = 0; }
      // 已有动态列表时原地增量更新；首次拿到快照时才整体渲染一次。
      if (!patchFeedDom() && feedVisible()) renderFeedKeepFocus();
    };
    const applyDone = (ev) => {
      if (!F.data) F.data = { artists: [], total_artists: 0, total_news: 0, total_releases: 0, updated_at: 0, partial: false, refreshed_at: 0 };
      if (typeof ev.total_artists === 'number') F.data.total_artists = ev.total_artists;
      if (typeof ev.total_news === 'number') F.data.total_news = ev.total_news;
      if (typeof ev.total_releases === 'number') F.data.total_releases = ev.total_releases;
      if (typeof ev.peers_shared === 'number') F.data.peers_shared = ev.peers_shared;
      if (typeof ev.refreshed_at === 'number') F.data.refreshed_at = ev.refreshed_at;
      if (typeof ev.updated_at === 'number' && ev.updated_at) F.data.updated_at = ev.updated_at;
      F.data.partial = !!ev.partial;
      F.data.warming = !!ev.warming;
      F.loadedAt = Date.now();
      gotSnapshot = true;
      if (F.data.warming) scheduleFeedWarmPoll();
      else F.warmPolls = 0;
    };
    const handleEvent = (ev) => {
      if (!ev || !ev.type) return;
      if (ev.type === 'snapshot' && ev.snapshot) applySnapshot(ev.snapshot);
      else if (ev.type === 'artists' && Array.isArray(ev.artists)) {
        const prevPeers = F.data ? F.data.peers_shared : 0;
        const contentChanged = mergeFeedArtists(ev.artists);
        if (typeof ev.peers_shared === 'number' && F.data) F.data.peers_shared = ev.peers_shared;
        const peersChanged = F.data && prevPeers !== F.data.peers_shared;
        if (contentChanged || peersChanged) scheduleRender();
      } else if (ev.type === 'artist' && ev.artist) {
        if (mergeFeedArtists([ev.artist])) scheduleRender();
      } else if (ev.type === 'done') {
        applyDone(ev);
      }
    };
    try {
      const ctrl = new AbortController();
      F.abort = ctrl;
      const streamBase = await desktopStreamBase();
      const resp = await fetch((streamBase || '') + '/api/activity/feed/stream' + (force ? '?refresh=1' : ''), {
        method: 'GET', signal: ctrl.signal, headers: { 'Accept': 'application/x-ndjson' }, cache: 'no-store',
      });
      if (!resp.ok || !resp.body || typeof resp.body.getReader !== 'function') throw new Error('stream unavailable');
      const reader = resp.body.getReader();
      const dec = new TextDecoder();
      let buf = '';
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let idx;
        while ((idx = buf.indexOf('\n')) >= 0) {
          const line = buf.slice(0, idx).trim();
          buf = buf.slice(idx + 1);
          if (!line) continue;
          try { handleEvent(JSON.parse(line)); } catch (_) { /* ignore malformed line */ }
        }
      }
      buf += dec.decode();
      if (buf.trim()) { try { handleEvent(JSON.parse(buf.trim())); } catch (_) { /* ignore */ } }
    } catch (_) { /* stream 不可用时回退普通接口 */ }
    if (seq !== F.seq) return;
    if (!gotSnapshot) {
      try {
        const r = await api('GET', '/api/activity/feed' + (force ? '?refresh=1' : ''));
        if (seq !== F.seq) return;
        F.data = r;
        F.loadedAt = Date.now();
        F.loading = false;
        if (force) { F.newsLimit = 40; F.releaseLimit = 24; F.warmPolls = 0; }
        if (r && r.warming) scheduleFeedWarmPoll();
        else if (r) F.warmPolls = 0;
      } catch (e) {
        if (seq !== F.seq) return;
        if (F.data && force) toast(e.message || T('刷新失败'));
        else if (!F.data) F.error = e.message || T('动态加载失败');
      }
    }
    if (seq === F.seq) {
      if (F.patchTimer) { clearTimeout(F.patchTimer); F.patchTimer = null; }
      F.loading = false;
      F.refreshing = false;
      F.streaming = false;
      F.abort = null;
      if (feedVisible() && !patchFeedDom()) renderFeedKeepFocus();
    }
  }

  function switchHtml(act, checked) {
    return `<label class="switch"><input type="checkbox" data-act="${act}" ${checked ? 'checked' : ''}><span></span></label>`;
  }

  function peerRow(p) {
    const name = p.name || (p.source === 'session' ? T('入站会话节点') : T('未命名节点'));
    const srcLabel = { mdns: T('局域网发现'), manual: T('手动添加'), discovery: T('公网发现'), session: T('对方已连接本机') }[p.source] || p.source;
    const state = p.online ? T('在线') : (p.session === 'stale' ? T('待刷新') : T('离线'));
    const info = `${p.id.slice(0, 16)}… · ${T('缓存 {n} 首', { n: p.catalog_tracks || 0 })}${p.catalog_error ? ' · ' + esc(p.catalog_error) : ''} · ${state}`;
    return `<div class="peer-row">
      <span class="dot ${p.online ? 'on' : ''}"></span>
      <div class="peer-main">
        <div class="peer-name">${esc(name)} <span class="tag">${srcLabel}</span></div>
        <div class="peer-id" title="${esc(p.id)}">${info}</div>
      </div>
      <div class="peer-actions">
        <button class="btn sm" data-act="refresh-peer" data-id="${esc(p.id)}">${T('刷新目录')}</button>
        ${p.manual ? `<button class="btn sm ghost" data-act="remove-peer" data-id="${esc(p.id)}">${T('移除')}</button>` : ''}
      </div>
    </div>`;
  }

  function isBrowserMode() {
    return !(window.runtime && typeof window.runtime.WindowMinimise === 'function');
  }

  function isStandaloneDisplay() {
    try {
      return window.matchMedia('(display-mode: standalone)').matches
        || window.matchMedia('(display-mode: window-controls-overlay)').matches
        || window.navigator.standalone === true;
    } catch (_) {
      return false;
    }
  }

  function isTempAppWindow() {
    try {
      return new URLSearchParams(window.location.search).get('launch') === 'app'
        && (window.matchMedia('(display-mode: standalone)').matches
          || window.matchMedia('(display-mode: window-controls-overlay)').matches
          || window.navigator.standalone === true);
    } catch (_) {
      return false;
    }
  }

  function pwaPromptDismissed() {
    try { return localStorage.getItem('musicnet.pwaPromptDismissed') === '1'; } catch (_) { return false; }
  }

  function markPwaPromptDismissed() {
    try { localStorage.setItem('musicnet.pwaPromptDismissed', '1'); } catch (_) { /* ignore */ }
  }

  function hasFolderPicker() {
    const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
    return !!(bridge && typeof bridge.ChooseFolder === 'function') || isBrowserMode();
  }

  async function chooseFolder(title, current) {
    const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
    if (bridge && typeof bridge.ChooseFolder === 'function') {
      return await bridge.ChooseFolder(title, current || '');
    }
    const r = await api('POST', '/api/browser/folder', { title, current: current || '' });
    return (r && r.path) || '';
  }

  let desktopStreamBaseCache = '';
  let desktopStreamBasePromise = null;

  async function desktopStreamBase() {
    const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
    if (!bridge || typeof bridge.LocalStreamBase !== 'function') return '';
    if (desktopStreamBaseCache) return desktopStreamBaseCache;
    if (!desktopStreamBasePromise) {
      desktopStreamBasePromise = Promise.resolve(bridge.LocalStreamBase()).then((v) => {
        desktopStreamBaseCache = String(v || '').replace(/\/+$/, '');
        return desktopStreamBaseCache;
      }).catch(() => '').finally(() => { desktopStreamBasePromise = null; });
    }
    return desktopStreamBasePromise;
  }

  function cacheTaskInnerHtml() {
    const ci = (S.status && S.status.cache) || {};
    const task = ci.scan || S.cache.task;
    if (!task) return '';
    const state = task.state || '';
    const pct = Math.max(0, Math.min(100, Number(task.progress) || 0));
    if (state === 'running') {
      return `<div class="cache-task running">
        <div class="cache-task-line"><span class="cache-spin"></span><span>${esc(task.message || T('处理中…'))}</span></div>
        <div class="cache-bar"><i style="width:${pct}%"></i></div>
      </div>`;
    }
    if (state === 'error') {
      return `<div class="cache-task error"><div class="cache-task-line">${esc(task.error || task.message || T('操作失败'))}</div></div>`;
    }
    const skipped = Number(task.skipped) || 0, failed = Number(task.failed) || 0;
    const detail = (skipped || failed) ? ` · ${T('跳过')} ${skipped} · ${T('失败')} ${failed}` : '';
    return `<div class="cache-task ok"><div class="cache-task-line">${esc(task.message || T('已完成'))}${detail}</div></div>`;
  }

  function updateCacheTaskBox() {
    const wrap = $('#cache-task-wrap');
    if (wrap) wrap.innerHTML = cacheTaskInnerHtml();
  }

  function cacheCardHtml() {
    const ci = (S.status && S.status.cache) || {};
    const task = ci.scan || S.cache.task;
    const running = !!(task && task.state === 'running');
    const inputVal = (S.cache.input !== null && S.cache.input !== undefined) ? S.cache.input : (ci.dir || '');
    const libInputVal = S.cache.libInput || '';
    const libDirs = Array.isArray(ci.library_dirs) ? ci.library_dirs : [];
    const picker = hasFolderPicker();
    const localTracks = Number(ci.local_tracks) || 0;
    const localBytes = Number(ci.local_bytes) || 0;
    const managedBytes = Number(ci.managed_bytes) || 0;
    const settings = S.settings || {};
    const limitGB = Number(settings.cache_limit_gb) || 0;
    const limitInputVal = (S.cache.limitInput !== null && S.cache.limitInput !== undefined)
      ? S.cache.limitInput
      : (limitGB > 0 ? String(limitGB) : '');
    const overLimit = limitGB > 0 && managedBytes >= limitGB * (1 << 30);
    const limitHint = overLimit
      ? T('已达上限，新增缓存时会自动清理最久未使用的内容')
      : (limitGB > 0
        ? T('已用 {used} / 上限 {limit} GB', { used: fmtBytes(managedBytes), limit: limitGB })
        : T('已用 {used} · 不限', { used: fmtBytes(managedBytes) }));
    const dis = running ? ' disabled' : '';
    const libRows = libDirs.length
      ? `<div class="lib-list">${libDirs.map((d) => `<div class="lib-row">
          <span class="lib-path kv-mono" title="${esc(d)}">${esc(d)}</span>
          <button class="btn sm ghost" data-act="cache-remove-lib" data-dir="${esc(d)}"${dis}>${T('移除')}</button>
        </div>`).join('')}</div>`
      : `<div class="lib-empty">${T('还没有添加本地曲库文件夹')}</div>`;
    return `<section class="card cache-card">
      <h3>${T('缓存目录与本地曲库')}</h3>
      <div class="cache-block">
        <div class="cache-block-title">${T('下载缓存目录')} <span class="muted">${ci.dir && ci.dir === ci.default_dir ? T('默认位置') : T('自定义位置')}</span></div>
        <div class="card-row"><span>${T('当前生效目录')}</span><span class="kv-mono">${esc(ci.dir || '—')}</span></div>
        <div class="row cache-dir-row">
          <input type="text" id="cache-dir-input" placeholder="${T('例如 D:\\Cache 或 \\\\NAS\\Music（留空使用默认目录）')}" value="${esc(inputVal)}" autocomplete="off" spellcheck="false"${dis}>
          ${picker ? `<button class="btn" data-act="cache-pick-dir"${dis}>${T('选择文件夹…')}</button>` : ''}
          <button class="btn primary" data-act="cache-apply-dir"${dis}>${T('应用')}</button>
        </div>
        <div class="row cache-dir-actions">
          <button class="btn sm ghost" data-act="cache-default-dir"${dis}>${T('恢复默认目录')}</button>
          <span class="muted">${T('默认：{dir}', { dir: esc(ci.default_dir || '—') })}</span>
        </div>
        <div class="row cache-limit-row">
          <span class="cache-limit-label">${T('容量上限')}</span>
          <input type="number" id="cache-limit-input" min="0" step="0.5" placeholder="${T('不限')}" value="${esc(limitInputVal)}"${dis}>
          <span class="cache-limit-unit">GB</span>
          <button class="btn sm" data-act="cache-save-limit"${dis}>${T('保存上限')}</button>
          <span class="muted${overLimit ? ' over' : ''}">${esc(limitHint)}</span>
        </div>
      </div>
      <div class="cache-block">
        <div class="cache-block-title">${T('本地曲库文件夹')} <span class="muted">${T('已识别 {n} 首 · {size}', { n: localTracks, size: fmtBytes(localBytes) })}</span></div>
        ${libRows}
        <div class="row cache-dir-row cache-lib-row">
          <input type="text" id="cache-lib-input" placeholder="${T('例如 D:\\Music 或 \\\\NAS\\Music')}" value="${esc(libInputVal)}" autocomplete="off" spellcheck="false"${dis}>
          ${picker ? `<button class="btn" data-act="cache-pick-lib"${dis}>${T('选择文件夹…')}</button>` : ''}
          <button class="btn primary" data-act="cache-add-lib"${dis}>${T('添加并扫描')}</button>
        </div>
        <div class="row cache-dir-actions">
          <button class="btn sm ghost" data-act="cache-rescan"${dis}>${T('重新扫描本地曲库')}</button>
        </div>
      </div>
      <div id="cache-task-wrap">${cacheTaskInnerHtml()}</div>
      <p class="hint">${T('缓存目录用于保存从在线音源下载的歌曲；本地曲库可添加多个文件夹（本机硬盘、移动硬盘或 NAS 挂载路径），其中的音乐会被直接登记并共享到 Yao 网络，不会复制或移动原文件。')}</p>
    </section>`;
  }

  function contribCardHtml() {
    const c = S.p2p.contrib || {};
    const calls = Number(c.total_calls) || 0;
    const bytes = Number(c.total_bytes) || 0;
    const pts = Number(c.total_points) || 0;
    const recent = Array.isArray(c.recent) ? c.recent : [];
    const rows = recent.length
      ? recent.map((r) => {
          const kind = r.kind === 'local' ? T('本地曲库') : T('缓存');
          const title = r.title ? (r.artist ? `${r.title} — ${r.artist}` : r.title) : T('未知曲目');
          const peer = r.peer_name || (r.peer_id ? String(r.peer_id).slice(0, 8) : T('其他节点'));
          return `<div class="contrib-row">
            <div class="contrib-main">
              <div class="contrib-title" title="${esc(title)}">${esc(title)} <span class="tag">${kind}</span></div>
              <div class="contrib-meta">${esc(peer)} · ${esc(fmtWhen(r.at))}</div>
            </div>
            <div class="contrib-side"><span>${fmtBytes(r.bytes)}</span><b>${T('+{n} 积分', { n: Number(r.points) || 0 })}</b></div>
          </div>`;
        }).join('')
      : `<div class="empty">${T('还没有其他节点取用过你共享的音乐。对方通过 Yao 网络从你这里取歌时，会在这里记录对方、曲目和流量并计积分。')}</div>`;
    return `<section class="card contrib-card">
      <h3>${T('我的贡献')} <span class="muted">${T('本地音乐被其他节点调用时自动记录')}</span></h3>
      <div class="contrib-stats">
        <div><b>${calls}</b><span>${T('被调用次数')}</span></div>
        <div><b>${fmtBytes(bytes)}</b><span>${T('提供流量')}</span></div>
        <div><b>${pts}</b><span>${T('获得积分')}</span></div>
      </div>
      <div class="contrib-stats contrib-today">
        <div><b>${fmtBytes(Number(c.today_bytes) || 0)}</b><span>${T('今日上传')}</span></div>
        <div><b>${Number(c.today_points) || 0}</b><span>${T('今日积分')}</span></div>
        <div><b>${Number(c.today_peers) || 0}</b><span>${T('今日服务节点')}</span></div>
      </div>
      <div class="contrib-list">${rows}</div>
      <p class="hint">${esc(c.rule ? T(c.rule) : T('每为其他节点提供 1 MB 音乐流量计 1 积分（不足 1 MB 按 1 分计）'))}</p>
    </section>`;
  }

  function heatCardHtml() {
    const h = S.heat.data;
    const tracks = (h && Array.isArray(h.tracks)) ? h.tracks : [];
    let body;
    if (!h) {
      body = `<div class="empty">${T('正在汇总在线节点的 P2P 取用热度…')}</div>`;
    } else if (!tracks.length) {
      body = `<div class="empty">${T('还没有 P2P 取用热度。其他节点从在线节点取歌后，这里会按近 7 天独立取用节点数和次数汇总热门曲目。')}</div>`;
    } else {
      body = `<div class="contrib-list">${tracks.slice(0, 10).map((t, i) => {
        const title = t.title ? (t.artist ? `${t.title} — ${t.artist}` : t.title) : T('未知曲目');
        return `<div class="contrib-row" title="${esc(title)}">
          <div class="contrib-main">
            <div class="contrib-title">${i + 1}. ${esc(title)}</div>
            <div class="contrib-meta">${T('{listeners} 个节点取用 · {serves} 次有效取用', { listeners: Number(t.listeners) || 0, serves: Number(t.serves) || 0 })}</div>
          </div>
          <div class="contrib-side"><b>${T('热度 {n}', { n: Number(t.score) || 0 })}</b></div>
        </div>`;
      }).join('')}</div>`;
    }
    const sub = h ? T('近 7 天在线节点 P2P 取用热度 · {nodes} 个节点参与统计', { nodes: Number(h.nodes) || 0 }) : '';
    return `<section class="card heat-card">
      <div class="heat-head">
        <h3>${T('网络热门曲目')} <span class="muted">${esc(sub)}</span></h3>
        <button class="btn sm ghost" data-act="heat-refresh" title="${T('向在线节点重新汇总热度')}">${T('刷新热度')}</button>
      </div>
      ${body}
      <p class="hint">${T('热度分 = 独立取用节点数 × 100 + 有效节点日 × 10（同一节点每天只计 1 次，跨节点去重）；仅反映在线节点通过 P2P 取歌的近似热度。')}</p>
    </section>`;
  }

  function nowRowHtml(e) {
    const title = e.title || T('未知曲目');
    const artist = e.artist || T('未知歌手');
    const node = e.node_id || '';
    const short = node ? node.slice(0, 8) : '—';
    const tip = T('左键播放 · 右键进入该节点共享歌单');
    return `<div class="now-row" data-act="now-play" data-title="${esc(title)}" data-artist="${esc(e.artist || '')}" data-node="${esc(node)}" tabindex="0" role="button" title="${esc(tip)}">
      <div class="now-cover">${coverHtml(e.cover || '', '♪')}</div>
      <div class="now-main">
        <div class="now-title">${esc(title)}</div>
        <div class="now-artist">${esc(artist)}${e.album ? ' · ' + esc(e.album) : ''}</div>
      </div>
      <div class="now-node" title="${T('节点 ID：{owner}', { owner: node })}"><span class="dot on"></span><span class="kv-mono">${esc(short)}</span></div>
      <button class="icon-btn now-play-btn" data-act="now-play" data-title="${esc(title)}" data-artist="${esc(e.artist || '')}" data-node="${esc(node)}" title="${T('播放这首歌')}" aria-label="${T('播放这首歌')}">${ICON.play}</button>
    </div>`;
  }

  function nowCardHtml() {
    const n = S.now.data;
    const entries = (n && Array.isArray(n.entries)) ? n.entries : [];
    let body;
    if (!n && S.now.loading) {
      body = `<div class="empty">${T('正在汇总在线节点正在听的歌曲…')}</div>`;
    } else if (!n) {
      body = `<div class="empty err">${esc(S.now.error || T('暂时无法读取在线节点正在听的歌曲'))}</div>`;
    } else if (!entries.length) {
      body = `<div class="empty">${T('现在还没有其他在线节点在播放音乐。当其他节点播放歌曲时，会出现在这里。')}</div>`;
    } else {
      body = `<div class="now-list">${entries.map(nowRowHtml).join('')}</div>`;
    }
    const sub = n ? T('{n} 个节点正在听', { n: Number(n.nodes) || entries.length }) : '';
    return `<section class="card now-card">
      <div class="heat-head">
        <h3>${T('大家正在听')} <span class="muted">${esc(sub)}</span></h3>
        <button class="btn sm ghost" data-act="now-refresh" title="${T('重新向在线节点汇总正在听的歌曲')}">${T('刷新')}</button>
      </div>
      ${body}
      <p class="hint">${T('左键播放这首歌；右键可进入该节点分享的共享歌单。节点只上报歌名、歌手、专辑与封面，不包含本地路径或播放来源；可在「节点」页关闭共享。')}</p>
    </section>`;
  }

  const LIST_PREVIEW_COUNT = 5;

  // 长列表默认只展示最近几条，避免页面被日志/节点/记录撑得很长；
  // 点击「查看全部」后在固定高度滚动容器内查看其余条目。
  function listExpandBtn(key, total, preview = LIST_PREVIEW_COUNT) {
    if (total <= preview) return '';
    const on = !!(S.listExpanded && S.listExpanded[key]);
    return `<button class="btn sm ghost list-expand-btn" data-act="toggle-list-expand" data-key="${esc(key)}" aria-expanded="${on ? 'true' : 'false'}">${on ? T('收起') : T('查看全部')}</button>`;
  }

  function expandableListHtml(key, items, rowFn, preview = LIST_PREVIEW_COUNT, listClass = '') {
    const on = !!(S.listExpanded && S.listExpanded[key]);
    const shown = on ? items : items.slice(0, preview);
    const scroll = on && items.length > preview ? ' list-scroll' : '';
    const cls = ('list-items ' + listClass + scroll).trim();
    return `<div class="${cls}" data-scroll-key="${esc(key)}">${shown.map(rowFn).join('')}</div>`;
  }

  function connLogRouteLabel(e) {
    if (e.route === 'lan') return T('局域网直连');
    if (e.route === 'direct') return T('打洞直连');
    if (e.route === 'relay') return T('中继转发');
    if (e.route === 'offline') return T('连续离线');
    return T('连接失败');
  }

  function connLogMessage(e) {
    if (e.route === 'lan') return T('同一局域网内直接连通，不经过公网中转');
    if (e.route === 'direct') return T('已建立点对点直连，歌曲与更新不经过公网服务器');
    if (e.route === 'relay') return T('直连未成功，经公网服务器中继转发');
    if (e.route === 'offline') return T('连续多次离线，已从节点列表移除');
    return T('直连与中继均未成功，稍后会自动重试');
  }

  function connLogCardHtml() {
    const entries = Array.isArray(S.p2p.connLog) ? S.p2p.connLog : [];
    const list = entries.slice(0, 30);
    const rows = list.map((e) => {
      const id = String(e.peer_id || '').slice(0, 8);
      const name = e.peer_name ? esc(e.peer_name) : T('节点 {id}', { id });
      const addr = e.addr ? ` · <span class="kv-mono">${esc(e.addr)}</span>` : '';
      const meta = `${fmtWhen(e.at)} · ${connLogMessage(e)}${e.addr ? ` · ${e.addr}` : ''}`;
      return `<div class="contrib-row">
        <div class="contrib-main">
          <div class="contrib-title"><span class="tag">${connLogRouteLabel(e)}</span> ${name} <span class="muted">${esc(id)}</span></div>
          <div class="contrib-meta" title="${esc(meta)}">${esc(fmtWhen(e.at))} · ${connLogMessage(e)}${addr}</div>
        </div>
        <div class="contrib-side"><span class="dot ${e.ok ? 'on' : ''}"></span></div>
      </div>`;
    });
    const body = list.length
      ? expandableListHtml('p2p-conn', rows, (r) => r, LIST_PREVIEW_COUNT, 'contrib-list')
      : `<div class="empty">${T('还没有连接记录。本机与其它节点建立直连或中继连接后会记录在这里。')}</div>`;
    return `<section class="card">
      <div class="list-card-head"><h3>${T('连接日志')} <span class="muted">${T('最近 {n} 条', { n: list.length })}</span></h3>${listExpandBtn('p2p-conn', list.length)}</div>
      ${body}
      <p class="hint">${T('记录本机与其它节点的直连、中继与连接失败情况，自动刷新；完整历史日志保存在数据目录的 musicnet.log。')}</p>
    </section>`;
  }

  function fmtUptime(sec) {
    sec = Math.max(0, Math.floor(Number(sec) || 0));
    const d = Math.floor(sec / 86400);
    const h = Math.floor((sec % 86400) / 3600);
    const m = Math.floor((sec % 3600) / 60);
    const s = sec % 60;
    if (d > 0) return `${d}d ${h}h ${m}m`;
    if (h > 0) return `${h}h ${m}m`;
    if (m > 0) return `${m}m ${s}s`;
    return `${s}s`;
  }

  function runtimeCardHtml() {
    const rt = S.runtime;
    if (!rt) {
      return `<section class="card"><h3>${T('运行状态')}</h3><div class="empty">${T('正在读取运行状态…')}</div></section>`;
    }
    const mem = rt.memory || {};
    const storage = rt.storage || {};
    const cacheInfo = rt.cache || {};
    const go = rt.go || {};
    const rss = Number(mem.rss_bytes) || 0;
    const heap = Number(mem.heap_alloc) || 0;
    const memText = rss > 0 ? `${fmtBytes(rss)}${heap > 0 ? ' · ' + T('堆 {size}', { size: fmtBytes(heap) }) : ''}` : fmtBytes(heap);
    const cpuPct = Number(rt.cpu_percent);
    const limitBytes = Number(cacheInfo.limit_bytes) || 0;
    const cacheUsage = limitBytes > 0
      ? T('{used} / {limit}', { used: fmtBytes(Number(cacheInfo.managed_bytes) || 0), limit: fmtBytes(limitBytes) })
      : fmtBytes(Number(cacheInfo.bytes) || 0);
    return `<section class="card">
      <h3>${T('运行状态')} <span class="muted">${T('自动刷新')}</span></h3>
      <div class="card-row"><span>${T('运行时长')}</span><span>${esc(fmtUptime(rt.uptime_seconds))}${rt.version ? ' · v' + esc(rt.version) : ''}</span></div>
      <div class="card-row"><span>${T('CPU 占用')}</span><span>${Number.isFinite(cpuPct) && cpuPct >= 0 ? cpuPct.toFixed(1) + '%' : '—'}</span></div>
      <div class="card-row"><span>${T('内存占用')}</span><span>${esc(memText)}</span></div>
      <div class="card-row"><span>${T('协程数')}</span><span>${Number(go.goroutines) || 0}${go.num_cpu ? ` · ${T('{n} 核', { n: go.num_cpu })}` : ''}</span></div>
      <div class="card-row"><span>${T('缓存占用')}</span><span>${Number(cacheInfo.tracks) || 0} ${T('首')} · ${cacheUsage}</span></div>
      <div class="card-row"><span>${T('日志占用')}</span><span>${fmtBytes(Number(storage.log_bytes) || 0)} · ${T('{n} 个文件', { n: Number(storage.log_files) || 0 })}</span></div>
      <div class="card-row"><span>${T('更新包占用')}</span><span>${fmtBytes(Number(storage.updates_bytes) || 0)} · ${T('{n} 个文件', { n: Number(storage.updates_files) || 0 })}</span></div>
      <div style="margin-top:12px;display:flex;gap:8px;flex-wrap:wrap">
        <button class="btn" data-act="runtime-refresh">${T('刷新状态')}</button>
        <button class="btn" data-act="runtime-trim">${T('释放内存')}</button>
        <button class="btn" data-act="runtime-copy">${T('复制诊断信息')}</button>
        <button class="btn" data-act="runtime-export">${T('导出诊断信息')}</button>
      </div>
      <p class="hint">${T('诊断信息包含当前资源占用、节点/更新状态与最近日志，导出的文件会保存在浏览器下载目录。')}</p>
    </section>`;
  }

  function deviceSyncCardHtml() {
    const settings = S.settings || {};
    const st = S.deviceSync;
    const enabled = !!settings.device_sync_enabled;
    const key = settings.device_sync_key || '';
    let statusText = T('未开启');
    if (enabled && st) {
      if (st.syncing) statusText = T('正在同步…');
      else if (!st.key_set) statusText = T('同步码未设置或格式无效');
      else if (st.last_error) statusText = T('同步异常：{err}', { err: esc(st.last_error) });
      else if (st.last_sync_at) statusText = T('已同步 {when}', { when: fmtWhen(st.last_sync_at) });
      else statusText = T('等待同步');
    } else if (enabled) {
      statusText = T('正在读取同步状态…');
    }
    const syncedN = st ? Number(st.peers_synced) || 0 : 0;
    const triedN = st ? Number(st.peers_tried) || 0 : 0;
    const devices = (st && Array.isArray(st.devices)) ? st.devices : [];
    const deviceText = devices.length
      ? devices.map((id) => `…${String(id).slice(-6)}`).join('、')
      : T('暂无（其他设备在线后会自动同步）');
    return `<section class="card">
      <h3>${T('设备同步')} <span class="muted">${T('仅自有设备')}</span></h3>
      <div class="card-row"><span>${T('开启设备同步')}</span>${switchHtml('toggle-device-sync', enabled)}</div>
      <div class="card-row"><span>${T('同步码')}</span><span style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
        <input type="text" id="device-sync-key" class="field sync-key-input" value="${esc(key)}" placeholder="${T('开启后自动生成，或粘贴其他设备的同步码')}" style="min-width:220px;max-width:360px" autocomplete="off" spellcheck="false">
        <button class="btn" data-act="sync-save-key">${T('保存同步码')}</button>
        <button class="btn" data-act="sync-copy-key" ${key ? '' : 'disabled'}>${T('复制')}</button>
        <button class="btn" data-act="sync-show-qr" ${key ? '' : 'disabled'}>${T('显示二维码')}</button>
        <button class="btn" data-act="sync-regenerate">${T('重新生成')}</button>
      </span></div>
      <div class="card-row"><span>${T('同步状态')}</span><span>${statusText}</span></div>
      <div class="card-row"><span>${T('已同步设备')}</span><span>${syncedN ? T('{n} 台', { n: syncedN }) : T('0 台')}${triedN > syncedN ? ` · ${T('尝试 {n} 台', { n: triedN })}` : ''}${devices.length ? ` · ${esc(deviceText)}` : (enabled ? ` · ${T('暂无（其他设备在线后会自动同步）')}` : '')}</span></div>
      <div style="margin-top:12px;display:flex;gap:8px;flex-wrap:wrap">
        <button class="btn" data-act="sync-now" ${enabled ? '' : 'disabled'}>${T('立即同步')}</button>
      </div>
      <p class="hint">${T('在其他设备打开设备同步并粘贴同一个同步码，即可自动同步收藏歌曲、收藏歌单、我的歌单与可同步设置（音质、平台、语言、缓存上限等）；同步内容会加密后经 Yao 网络传输，缓存目录和本地曲库路径不会同步。')}</p>
    </section>`;
  }

  function seedControlHtml() {
    const settings = S.settings || {};
    const st = S.p2p.status || {};
    const curLimit = Number(settings.seed_upload_limit_kb) || 0;
    const limitVal = (S.cache.seedLimitInput !== null && S.cache.seedLimitInput !== undefined)
      ? S.cache.seedLimitInput
      : (curLimit > 0 ? String(curLimit) : '');
    const schedOn = !!settings.seed_schedule_enabled;
    const startVal = (S.cache.seedStartInput !== null && S.cache.seedStartInput !== undefined)
      ? S.cache.seedStartInput
      : (settings.seed_schedule_start || '00:00');
    const endVal = (S.cache.seedEndInput !== null && S.cache.seedEndInput !== undefined)
      ? S.cache.seedEndInput
      : (settings.seed_schedule_end || '00:00');
    let stateText = T('当前全天允许做种');
    if (settings.seeding === false) stateText = T('做种已关闭，当前不会向其他节点上传音频');
    else if (schedOn) stateText = st.seed_schedule_active === false ? T('当前不在做种时段，已暂停音频上传') : T('当前处于做种时段，允许上传');
    return `<div class="seed-control cache-card">
      <div class="cache-limit-row">
        <span class="cache-limit-label">${T('做种上传限速')}</span>
        <input type="number" id="seed-limit-input" min="0" max="1048576" step="16" placeholder="${T('不限')}" value="${esc(limitVal)}">
        <span class="cache-limit-unit">KB/s</span>
        <button class="btn sm" data-act="seed-save-limit">${T('保存限速')}</button>
        <span class="muted">${curLimit > 0 ? esc(T('当前上限 {n} KB/s', { n: curLimit })) : T('不限速')}</span>
      </div>
      <div class="cache-limit-row">
        <span class="cache-limit-label">${T('做种时段')}</span>
        ${switchHtml('toggle-seed-schedule', schedOn)}
        ${schedOn ? `<input type="time" id="seed-start-input" class="seed-time-input" value="${esc(startVal)}">
        <span class="cache-limit-unit">→</span>
        <input type="time" id="seed-end-input" class="seed-time-input" value="${esc(endVal)}">
        <button class="btn sm" data-act="seed-save-schedule">${T('保存时段')}</button>` : ''}
        <span class="muted">${esc(stateText)}</span>
      </div>
      <div class="cache-limit-row">
        <span class="cache-limit-label">${T('仅共享白名单歌单')}</span>
        ${switchHtml('toggle-seed-whitelist', !!settings.seed_whitelist_enabled)}
        ${settings.seed_whitelist_enabled ? `<span class="muted">${esc(T('白名单允许做种 {n} 首音频（在歌单详情点「允许做种」加入）', { n: Number(S.whitelist.allowed_hashes) || 0 }))}</span>` : `<span class="muted">${T('关闭时共享全部本机缓存与本地曲库')}</span>`}
      </div>
      ${settings.seed_whitelist_enabled ? `<div class="cache-limit-row">
        <span class="cache-limit-label">${T('白名单包含本地曲库')}</span>
        ${switchHtml('toggle-seed-whitelist-local', !!settings.seed_whitelist_include_local)}
        <span class="muted">${T('开启后本地曲库文件也会加入做种白名单')}</span>
      </div>` : ''}
      <p class="hint">${T('默认不开启做种时段（全天做种）；上传限速只限制音乐音频做种流量。开启做种时段后，时段外会暂停音乐音频上传，且不会增加流量积分；目录、歌单与更新包不受影响。跨午夜可填写如 23:00 → 07:00。开启白名单后仅共享白名单歌单和（可选）本地曲库里的音乐，其余缓存不会上传给其他节点。')}</p>
    </div>`;
  }

  function fingerprintCardHtml() {
    const fp = S.fp;
    if (!fp) return `<section class="card"><h3>${T('重复歌曲 / 同曲不同源')}</h3><div class="empty">${T('正在读取音频指纹状态…')}</div></section>`;
    const scan = fp.scan || {};
    const groups = fp.groups || [];
    const pct = scan.total > 0 ? Math.round((scan.done / scan.total) * 100) : 0;
    let body;
    if (!fp.available) {
      body = `<div class="empty">${T('未检测到 ffmpeg：安装并加入 PATH 后重启软件，即可自动识别跨音源同一录音并合并为别名，避免重复占用缓存空间。')}</div>`;
    } else if (!groups.length) {
      body = `<div class="empty">${T('暂未发现同一录音对应多个来源的条目。')}</div>`;
    } else {
      body = `<div class="fp-groups">${groups.map((g) => `<div class="fp-group">
        <div class="fp-group-head">${esc((g.tracks[0] && g.tracks[0].title) || T('未命名'))} · ${esc((g.tracks[0] && g.tracks[0].artist) || '')}</div>
        ${(g.tracks || []).map((t) => `<div class="fp-track"><span class="fp-key">${esc(t.key)}</span><span class="muted">${esc(t.quality || '')}${t.source ? ' · ' + esc(t.source) : ''}</span><span class="kv-mono">${esc((t.hash || '').slice(0, 10))}</span></div>`).join('')}
      </div>`).join('')}</div>`;
    }
    const scanText = scan.running
      ? T('后台补算中 {done}/{total}（{pct}%）', { done: scan.done || 0, total: scan.total || 0, pct })
      : (fp.available ? `<button class="btn sm" data-act="fingerprint-scan">${T('后台补算指纹')}</button>` : '');
    return `<section class="card fp-card">
      <div class="health-head">
        <h3>${T('重复歌曲 / 同曲不同源')}</h3>
        ${scanText}
      </div>
      <div class="card-row"><span>${T('音频指纹')}</span><span>${fp.available ? T('已生成 {n} 个（同曲别名不重复占空间）', { n: Number(fp.fingerprint_count) || 0 }) : T('未启用')}</span></div>
      ${body}
      <p class="hint">${T('开启后，从其他节点取回的同一录音会通过指纹识别并复用本机已有音频，只登记为同曲别名；后台补算只读取本地缓存，不占用播放带宽。')}</p>
    </section>`;
  }

  function healthCardHtml() {
    const h = S.health;
    if (!h) return `<section class="card health-card"><h3>${T('健康诊断')}</h3><div class="empty">${T('正在检查节点状态…')}</div></section>`;
    const overallLabel = { ok: T('正常'), warn: T('有提示'), error: T('需处理') }[h.overall] || h.overall;
    const rows = (h.checks || []).map((c) => {
      const levelLabel = { ok: T('正常'), warn: T('提示'), error: T('异常'), info: T('信息') }[c.level] || c.level;
      return `<div class="health-row ${esc(c.level)}" title="${esc(levelLabel)}">
        <span class="health-dot"></span>
        <div class="health-text">
          <div class="health-title">${esc(T(c.title))}</div>
          <div class="health-detail">${esc(T(c.detail))}</div>
        </div>
      </div>`;
    }).join('');
    return `<section class="card health-card">
      <div class="health-head">
        <h3>${T('健康诊断')} <span class="health-pill ${esc(h.overall)}">${esc(overallLabel)}</span></h3>
        <button class="btn sm" data-act="health-refresh">${T('重新检查')}</button>
      </div>
      <p class="hint">${esc(T(h.summary))}</p>
      <div class="health-list">${rows}</div>
    </section>`;
  }

  function tplP2P() {
    const st = S.p2p.status;
    const peers = S.p2p.peers || [];
    const cacheInfo = (S.status && S.status.cache) || { tracks: 0, bytes: 0 };
    const settings = S.settings || {};
    if (!st) {
      return `<div class="view-head"><h1 class="view-title">${T('节点')}</h1></div>
        <div class="view-body">
          <div class="card"><div class="empty">${T('P2P 节点未启用（启动参数 -no-p2p 或节点初始化失败）。当前为纯本地播放器模式。')}</div></div>
          ${runtimeCardHtml()}
          ${deviceSyncCardHtml()}
          ${cacheCardHtml()}
          ${fingerprintCardHtml()}
          ${healthCardHtml()}
        </div>`;
    }
    const qualityOptions = QUALITY_OPTS.map(([v, label]) => ({ value: v, label: T(label) }));
    const qualitySel = ddHtml({ name: 'quality', options: qualityOptions, value: settings.quality || 'high', title: T('首选音质'), ariaLabel: T('首选音质') });
    const publishInfo = st.publishing
      ? T('正在后台自动发布…')
      : st.last_publish_at
        ? T('{when}（共享 {files} 个文件）', { when: fmtWhen(st.last_publish_at), files: st.published_files }) + (st.last_publish_err ? T(' · 告警: {err}', { err: esc(st.last_publish_err) }) : '')
        : T('启动后会自动发布…');
    const online = peers.filter((p) => p.online).length;
    const discoveryState = st.discovery_enabled
      ? (st.discovery_error
        ? T('登记失败: {err}', { err: esc(st.discovery_error) })
        : st.discovery_last_at
          ? T('已登记 · 发现 {n} 个节点', { n: st.discovery_peers || 0 }) + (st.public_addr ? ` · ${esc(st.public_addr)}` : '')
          : T('正在登记公网节点…'))
      : T('未配置公网发现服务器');
    const peerList = peers.length
      ? expandableListHtml('p2p-peers', peers, peerRow, LIST_PREVIEW_COUNT, 'peer-list')
      : `<div class="empty">${T('还没有发现其他节点。同一局域网的 MusicNet 会自动出现；跨网络可配置公网发现服务器，或把对方的见面卡粘贴到下方。')}</div>`;
    return `
      <div class="view-head">
        <h1 class="view-title">${T('节点')}</h1>
        <div class="view-sub">${T('通过 Yao 网络互相发现，优先从对方的缓存里取歌；你缓存过的歌也会分享给其他节点。')}</div>
      </div>
      <div class="view-body">
        <div class="grid-2">
          <section class="card">
            <h3>${T('本机节点')}</h3>
            <div class="card-row"><span>${T('节点 ID')}</span><span class="kv-mono">${esc(st.node_id)}</span></div>
            <div class="card-row"><span>${T('节点名称')}</span><span>${esc(st.name || '—')}</span></div>
            <div class="card-row"><span>${T('UDP 端口')}</span><span>${st.udp_port} · ${st.mdns ? T('mDNS 发现已开启') : T('mDNS 已关闭')}</span></div>
            <div class="card-row"><span>${T('公网发现')}</span><span>${discoveryState}</span></div>
            <div class="card-row"><span>${T('本地缓存')}</span><span>${T('{n} 首 · {size}', { n: cacheInfo.tracks, size: fmtBytes(cacheInfo.bytes) })}</span></div>
            <div class="card-row"><span>${T('本地曲库（已添加的文件夹）')}</span><span>${T('{n} 首 · {size}', { n: Number(cacheInfo.local_tracks) || 0, size: fmtBytes(Number(cacheInfo.local_bytes) || 0) })}</span></div>
            <div class="card-row"><span>${T('最近发布')}</span><span>${publishInfo}</span></div>
            <div class="card-row"><span>${T('做种（把缓存分享给网络）')}</span>${switchHtml('toggle-seeding', !!settings.seeding)}</div>
            ${seedControlHtml()}
            <div class="card-row"><span>${T('共享正在听（让网络看到我在听什么）')}</span>${switchHtml('toggle-share-now', settings.share_now_playing !== false)}</div>
            <div class="card-row"><span>${T('取歌时优先走 P2P')}</span>${switchHtml('toggle-p2p', !!settings.p2p_enabled)}</div>
            <div class="card-row"><span>${T('首选音质')}</span>${qualitySel}</div>
            <div style="margin-top:12px"><button class="btn" data-act="publish-now" ${st.publishing ? 'disabled' : ''}>${st.publishing ? T('正在后台发布…') : T('立即刷新发布')}</button></div>
          </section>
          <section class="card meet-card">
            <div class="list-card-head">
              <h3>${T('我的见面卡')}</h3>
              <button class="btn sm" data-act="copy-card">${T('复制见面卡')}</button>
            </div>
            <div class="meet-card-preview kv-mono" title="${esc(st.card)}">${esc(st.card)}</div>
            <p class="hint">${T('把这张卡发给另一台装有 MusicNet 的电脑，对方在下方「添加节点」粘贴即可连接；同一局域网内的设备还会通过 mDNS 自动互相发现。')}</p>
          </section>
        </div>
        ${fingerprintCardHtml()}
        ${healthCardHtml()}
        ${runtimeCardHtml()}
        ${deviceSyncCardHtml()}
        ${cacheCardHtml()}
        ${contribCardHtml()}
        <section class="card">
          <h3>${T('公网发现服务器')}</h3>
          <div class="row">
            <input type="text" id="discovery-url" placeholder="${T('例如 https://musicnet.example.com')}" value="${esc(settings.discovery_url || '')}" autocomplete="off" spellcheck="false">
            <button class="btn primary" data-act="save-discovery">${T('保存')}</button>
          </div>
          <p class="hint">${T('填写公网发现服务器地址后，会自动发现公网上的 MusicNet 节点；留空关闭公网发现。修改后立即生效。')}</p>
        </section>
        <section class="card">
          <h3>${T('添加节点')}</h3>
          <div class="row">
            <input type="text" id="peer-card" placeholder="${T('粘贴对方的见面卡（YAO1:...）')}" value="${esc(S.p2p.cardInput)}" autocomplete="off" spellcheck="false">
            <button class="btn primary" data-act="add-peer">${T('添加并连接')}</button>
          </div>
          <p class="hint">${T('连接建立后，对方缓存里的歌曲会在你播放同一首歌时被优先取回（显示「P2P · 节点名」），取回后自动落本地缓存并加入做种。')}</p>
        </section>
        <div class="grid-2">
          <section class="card">
            <div class="list-card-head"><h3>${T('在线节点')} <span class="muted">${T('{online} 在线 / 共 {total} 个', { online, total: peers.length })}</span></h3>${listExpandBtn('p2p-peers', peers.length)}</div>
            ${peerList}
          </section>
          ${connLogCardHtml()}
        </div>
      </div>`;
  }

  function updPeerLabel(p) {
    if (!p) return T('其他节点');
    return p.name ? `${p.name}（${String(p.id || '').slice(0, 8)}）` : T('节点 {id}', { id: String(p.id || '').slice(0, 8) });
  }

  function tplUpdate(bodyOnly = false) {
    const st = S.upd.status;
    const curVer = (st && st.current_version) || (S.status && S.status.version) || '';
    if (!st || !st.enabled) {
      const empty = `<div class="card"><div class="empty">${T('P2P 节点未启用，暂时无法使用 P2P 更新。')}</div></div>`;
      if (bodyOnly) return empty;
      return `<div class="view-head"><h1 class="view-title">${T('更新')}</h1></div>
        <div class="view-body">${empty}</div>`;
    }
    const local = st.local;
    let localHtml;
    if (local) {
      const sharing = st.seeding ? T('正在通过 Yao 网络共享') : T('未做种，其他节点暂时无法拉取');
      localHtml = `
        <div class="card-row"><span>${T('共享包')}</span><span>${esc(local.file_name)}</span></div>
        <div class="card-row"><span>${T('版本')}</span><span>${esc(local.version)}</span></div>
        <div class="card-row"><span>${T('大小')}</span><span>${fmtBytes(local.size)} · ${T('{n} 段', { n: (local.parts || []).length })}</span></div>
        <div class="card-row"><span>${T('发布时间')}</span><span>${esc(fmtWhen(local.published_at))}</span></div>
        <div class="card-row"><span>${T('共享状态')}</span><span>${sharing}</span></div>
        ${local.notes ? `<div class="card-row"><span>${T('更新说明')}</span><span>${esc(local.notes)}</span></div>` : ''}`;
    } else {
      localHtml = `<div class="empty">${T('正在自动共享当前版本…')}</div>`;
    }
    const localAndroid = local && local.android;
    const androidTask = st.task && st.task.kind === 'android' ? st.task : null;
    let androidLocalHtml = '';
    if (localAndroid) {
      let androidProg = '';
      if (androidTask && (androidTask.state === 'preparing' || androidTask.state === 'downloading' || androidTask.state === 'verifying')) {
        const pct = Math.max(0, Math.min(100, Number(androidTask.percent) || 0));
        const stateLabel = { preparing: T('准备中'), downloading: T('下载中'), verifying: T('校验中') }[androidTask.state] || androidTask.state;
        const title = `${T('安卓版更新包')}${androidTask.version ? ' v' + androidTask.version : ''} · ${stateLabel} ${pct.toFixed(0)}%`;
        androidProg = `<div class="android-upd-progress" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${pct.toFixed(0)}" title="${esc(title)}"><i style="width:${pct}%"></i></div>`;
      }
      androidLocalHtml = `
        <div class="card-row"><span>${T('安卓版共享包')}</span><span>v${esc(localAndroid.version)} · ${esc(localAndroid.file_name)}</span></div>
        <div class="card-row"><span>${T('安卓版大小')}</span><span>${fmtBytes(localAndroid.size)} · ${T('{n} 段', { n: (localAndroid.parts || []).length })}</span></div>${androidProg}`;
    }
    let publishProg = '';
    if (st.publishing) {
      const total = Math.max(1, Number(st.publish_total) || 1);
      const done = Math.min(total, Number(st.publish_done) || 0);
      const pct = Math.round((done / total) * 100);
      publishProg = `<div class="cache-task">
        <div class="cache-task-line"><span>${T('正在自动共享当前版本…')}</span><span>${T('{done}/{total} 段', { done, total })} · ${pct}%</span></div>
        <div class="cache-bar"><i style="width:${pct}%"></i></div>
      </div>`;
    } else if (st.publish_error) {
      publishProg = `<p class="hint">${T('共享失败：{err}', { err: esc(st.publish_error) })}</p>`;
    }

    let checkHtml = '';
    if (st.checking) {
      checkHtml = `<div class="cache-task"><div class="cache-task-line"><span>${ICON.spinner}</span><span>${T('正在向在线节点查询更新…')}</span></div></div>`;
    } else if (st.available) {
      const av = st.available;
      const peers = av.peers || [];
      const peerRows = peers.map((p) => `<span class="tag">${esc(updPeerLabel(p))}</span>`).join(' ');
      checkHtml = `<div class="cache-task">
        <div class="cache-task-line"><b>${T('发现新版本 {v}', { v: esc(av.version) })}</b><span>${fmtBytes(av.size)}</span></div>
        <div class="card-row"><span>${T('发布节点')}</span><span>${esc(av.publisher_name || String(av.publisher_id || '').slice(0, 8))}</span></div>
        <div class="card-row"><span>${T('发布时间')}</span><span>${esc(fmtWhen(av.published_at))}</span></div>
        <div class="card-row"><span>${T('可提供节点')}</span><span>${peerRows || '—'}</span></div>
        ${av.notes ? `<div class="card-row"><span>${T('更新说明')}</span><span>${esc(av.notes)}</span></div>` : ''}
      </div>
      <div style="margin-top:12px"><button class="btn primary" data-act="upd-download">${T('下载更新包')}（${fmtBytes(av.size)}）</button></div>`;
    } else if (st.checked_at && st.check_error) {
      checkHtml = `<div class="hint">${esc(st.check_error)}</div>`;
    } else if (st.checked_at) {
      checkHtml = `<div class="hint">${T('已是最新版本（{when} 检查）', { when: fmtWhen(st.checked_at) })}</div>`;
    } else {
      checkHtml = `<p class="hint">${T('查询在线节点发布的更新包，发现更高版本时可从多个节点并行拉取。')}</p>`;
    }

    let taskHtml = '';
    const task = st.task;
    if (task && task.kind !== 'android') {
      const stateLabel = { preparing: T('准备中'), downloading: T('下载中'), verifying: T('校验中'), ready: T('已完成'), error: T('失败') }[task.state] || task.state;
      const pct = Math.max(0, Math.min(100, Number(task.percent) || 0));
      const speed = task.speed_bps ? ` · ${fmtBytes(task.speed_bps)}/s` : '';
      const peers = task.peers || [];
      const isAndroidTask = task.kind === 'android';
      const taskKindLabel = isAndroidTask ? T('安卓安装包') : T('桌面安装包');
      taskHtml = `<section class="card">
        <h3>${T('下载任务')} <span class="muted">${taskKindLabel} · ${esc(stateLabel)}${task.version ? ' · v' + esc(task.version) : ''}</span></h3>
        <div class="cache-task">
          <div class="cache-task-line"><span>${task.file_name ? esc(task.file_name) : T('更新包')}</span><span>${fmtBytes(task.done)} / ${fmtBytes(task.total)} · ${pct.toFixed(1)}%${speed}</span></div>
          <div class="cache-bar"><i style="width:${pct}%"></i></div>
          <div class="cache-task-line"><span>${T('分块 {done}/{total}', { done: Number(task.blocks_done) || 0, total: Number(task.blocks_total) || 0 })}</span><span>${T('并行节点 {n}', { n: peers.length })}</span></div>
        </div>
        ${task.state === 'error' ? `<p class="hint">${T('下载失败：{err}', { err: esc(task.error || '') })}</p>` : ''}
        ${task.state === 'ready' && task.path ? `${isAndroidTask
          ? `<div class="card-row"><span>${T('已保存到')}</span><span class="kv-mono">${esc(task.path)}</span></div><p class="hint">${T('安卓安装包已下载并校验完成，可传到手机安装；不会安装到桌面版。')}</p>`
          : `<div class="card-row"><span>${T('已保存到')}</span><span class="kv-mono">${esc(task.path)}</span></div><div style="margin-top:12px"><button class="btn primary" data-act="upd-install">${T('安装并重启')}</button></div><p class="hint">${T('点击安装后播放器会自动关闭，替换为新版本并重新启动。')}</p>`}` : ''}
      </section>`;
    }

    const downloads = (st.downloads || []).filter((r) => r.kind !== 'android');
    const dlRow = (r) => {
      const ok = r.status === 'ok';
      const peers = (r.peers && r.peers.length ? r.peers.map(updPeerLabel).join('、') : '') || T('其他节点');
      const meta = `${esc(fmtWhen(r.at))} · ${fmtBytes(r.bytes)} · ${T('{s} 秒', { s: (Math.max(0, Number(r.duration_ms) || 0) / 1000).toFixed(1) })} · ${esc(peers)}`;
      const kindTag = r.kind === 'android' ? T('安卓版') : T('桌面版');
      return `<div class="contrib-row">
        <div class="contrib-main">
          <div class="contrib-title">${kindTag} v${esc(r.version)} <span class="tag">${ok ? T('成功') : T('失败')}</span></div>
          <div class="contrib-meta">${meta}</div>
          <div class="contrib-meta kv-mono">${esc(ok ? (r.path || '') : (r.error || ''))}</div>
        </div>
        <div class="contrib-side"><span>${esc(r.file_name || '')}</span></div>
      </div>`;
    };
    const dlRows = downloads.length
      ? expandableListHtml('upd-downloads', downloads, dlRow, LIST_PREVIEW_COUNT, 'contrib-list')
      : `<div class="empty">${T('还没有从其他节点拉取过更新包。拉取记录会保存在这里。')}</div>`;

    const serves = st.serves || [];
    const svRow = (r) => {
      const peer = r.peer_name ? `${r.peer_name}（${String(r.peer_id || '').slice(0, 8)}）` : T('节点 {id}', { id: String(r.peer_id || '').slice(0, 8) });
      return `<div class="contrib-row">
        <div class="contrib-main">
          <div class="contrib-title">v${esc(r.version)} <span class="tag">${esc(peer)}</span></div>
          <div class="contrib-meta">${esc(fmtWhen(r.at))} · ${T('{n} 块', { n: Number(r.blocks) || 0 })}</div>
        </div>
        <div class="contrib-side"><b>${fmtBytes(r.bytes)}</b></div>
      </div>`;
    };
    const svRows = serves.length
      ? expandableListHtml('upd-serves', serves, svRow, LIST_PREVIEW_COUNT, 'contrib-list')
      : `<div class="empty">${T('还没有其他节点从你这里拉取更新包。对方拉取时会在这里记录节点、版本与流量。')}</div>`;

    const body = `
        <section class="card">
          <h3>${T('当前版本')} <span class="muted">v${esc(curVer)}</span></h3>
          <div class="card-row"><span>${T('本地共享更新包')}</span><span>${local ? 'v' + esc(local.version) : T('无')}</span></div>
          ${localHtml}
          ${androidLocalHtml}
          ${publishProg}
          <p class="hint">${T('启动后会自动把当前运行的 MusicNet 程序作为更新包共享到 Yao 网络；发布新版本只需构建并运行新版本，同网络的其他节点即可发现并拉取。')}</p>
        </section>
        <section class="card">
          <h3>${T('检查更新')}</h3>
          ${checkHtml}
          <div style="margin-top:12px"><button class="btn" data-act="upd-check" ${st.checking ? 'disabled' : ''}>${st.checking ? T('正在检查…') : T('检查更新')}</button></div>
        </section>
        ${taskHtml}
        <div class="grid-2">
          <section class="card">
            <div class="list-card-head"><h3>${T('本机拉取记录')} <span class="muted">${T('最近 {n} 条', { n: downloads.length })}</span></h3>${listExpandBtn('upd-downloads', downloads.length)}</div>
            ${dlRows}
          </section>
          <section class="card">
            <div class="list-card-head"><h3>${T('本机提供记录')} <span class="muted">${T('最近 {n} 条', { n: serves.length })}</span></h3>${listExpandBtn('upd-serves', serves.length)}</div>
            ${svRows}
          </section>
        </div>`;
    if (bodyOnly) return body;
    return `
      <div class="view-head">
        <h1 class="view-title">${T('更新')}</h1>
        <div class="view-sub">${T('更新包通过 Yao P2P 分发：磁盘上只保留一个完整更新包，传输时自动分块，并可同时从多个节点并行拉取。')}</div>
      </div>
      <div class="view-body">${body}</div>`;
  }

  // 更新页轮询只替换 .view-body 内部内容，不重建滚动容器本身，避免下载进度刷新时把滚动位置顶回顶部。
  function patchUpdateView() {
    const body = mainScrollEl();
    if (!body) { renderViewKeepScroll(); return; }
    const top = body.scrollTop;
    const inner = captureInnerScroll(body);
    body.innerHTML = tplUpdate(true);
    body.scrollTop = top;
    restoreInnerScroll(body, inner);
    updateUpdateBadge();
  }

  function pwaAboutRow() {
    if (!isBrowserMode()) return '';
    let val;
    if (isTempAppWindow()) {
      val = `<button type="button" class="btn sm" data-act="install-pwa">${T('安装桌面应用')}</button>`;
    } else if (isStandaloneDisplay()) {
      val = `<span class="badge ok">${T('已作为桌面应用运行')}</span>`;
    } else if (pwaState.deferred && !pwaState.installed) {
      val = `<button type="button" class="btn sm" data-act="install-pwa">${T('安装桌面应用')}</button>`;
    } else {
      val = `<span class="muted">${T('浏览器窗口模式')}</span>`;
    }
    return `<div class="card-row"><span>${T('桌面应用')}</span>${val}</div>`;
  }

  function tplAbout() {
    const a = S.about.info;
    const head = `<div class="view-head">
      <h1 class="view-title">${T('关于')}</h1>
      <div class="view-sub">${T('版本信息、技术栈与使用帮助')}</div>
    </div>`;
    if (!a) {
      const body = S.about.error
        ? `<div class="empty err">${esc(S.about.error)} <button class="btn" data-act="about-reload" style="margin-left:10px">${T('重试')}</button></div>`
        : `<div class="empty">${T('正在读取版本信息…')}</div>`;
      return `${head}<div class="view-body"><div class="card">${body}</div></div>`;
    }
    const platform = a.platform || [a.os, a.arch].filter(Boolean).join('/') || '—';
    const curLang = (window.I18N_LANGS || []).find((l) => l.id === S.lang);
    const langName = curLang ? curLang.native : S.lang;
    const langDisplay = S.langPref === SYSTEM_LANG ? `${T('跟随系统')} · ${langName}` : langName;
    const browser = isBrowserMode();
    const stack = [
      browser
        ? { name: T('系统浏览器 / 本地服务'), detail: T('Go 本地 HTTP 服务 + 系统浏览器窗口，不依赖内嵌 WebView') }
        : { name: 'Wails v2', detail: `${a.wails_version || 'v2'} · ${T('桌面壳 / 原生 WebView')}` },
      { name: 'Go', detail: `${a.go_version || '—'} · ${T('后端语言与并发运行时')}` },
      { name: 'SQLite', detail: `${a.sqlite_version || 'SQLite'} · ${T('本地曲库、歌单与历史存储')}` },
      { name: 'Yao-Core', detail: T('进程内嵌 · P2P 节点 / DHT / 分块传输 / mDNS') },
      { name: 'music-lib', detail: T('多平台音源聚合，GD 音乐台 / Audius / Internet Archive 补充') },
      { name: 'HTML / CSS / JavaScript', detail: browser ? T('共享静态前端，由内嵌资源服务器提供') : T('原生静态前端，内嵌进单文件可执行程序') },
      { name: T('多语言'), detail: '简体中文 / English / 日本語 / 한국어 / Русский / Español' },
    ].map((it) => `<div class="stack-row">
      <div class="stack-name">${esc(it.name)}</div>
      <div class="stack-detail">${esc(it.detail)}</div>
    </div>`).join('');
    return `${head}
      <div class="view-body">
        <section class="card about-hero">
          <img class="about-logo" src="icon-128.png" alt="MusicNet">
          <div class="about-hero-main">
            <div class="about-name">MusicNet Desktop</div>
            <div class="about-tagline">${T('本地优先、P2P 共享缓存的桌面音乐播放器')}</div>
            <div class="about-tags">
              <span class="badge ok">v${esc(a.version || '—')}</span>
              <span class="badge origin">${T('本地运行')}</span>
            </div>
          </div>
        </section>
        <div class="grid-2 about-grid">
          <section class="card">
            <h3>${T('版本信息')}</h3>
            <div class="card-row"><span>${T('版本号')}</span><span class="kv-mono">v${esc(a.version || '—')}</span></div>
            <div class="card-row"><span>${T('运行平台')}</span><span>${esc(platform)}</span></div>
            <div class="card-row"><span>${T('Go 版本')}</span><span class="kv-mono">${esc(a.go_version || '—')}</span></div>
            <div class="card-row"><span>${T('界面语言')}</span><span>${esc(langDisplay)}</span></div>
            ${browser ? pwaAboutRow() : ''}
            <div class="card-row"><span>${T('帮助文件')}</span><button type="button" class="about-link kv-mono" data-act="open-help" title="${esc(T('打开帮助文件'))}">${esc(a.help_file || 'docs/HELP.md')}</button></div>
            <div class="card-row"><span>${T('更新日志')}</span><button type="button" class="about-link kv-mono" data-act="open-changelog" title="${esc(T('打开更新日志'))}">${esc(a.changelog_file || 'docs/RELEASE_NOTES.md')}</button></div>
          </section>
          <section class="card">
            <h3>${T('技术栈')}</h3>
            <div class="stack-list">${stack}</div>
          </section>
        </div>
        <section class="card about-notice">
          <h3>${T('版权声明')}</h3>
          <p>${T('MusicNet 仅是一个本地优先的音乐播放器与个人 P2P 共享工具，不提供、不托管任何音乐内容。应用内搜索到的在线音乐均来自第三方音源或开放接口，版权归原作者及权利人所有。请尊重著作权，支持正版音乐；如发现内容侵犯了您的权益，请联系作者处理。')}</p>
        </section>
      </div>`;
  }

  async function loadAbout(force = false) {
    if (S.about.loading) return;
    if (S.about.info && !force) return;
    S.about.loading = true;
    S.about.error = '';
    if (S.view === 'about') renderView();
    try {
      S.about.info = await api('GET', '/api/about');
    } catch (e) {
      S.about.error = e.message || T('读取版本信息失败');
    }
    S.about.loading = false;
    if (S.view === 'about') renderView();
  }

  async function loadHelp(force = false) {
    if (S.about.helpLoading) return;
    if (S.about.help && !force) return;
    S.about.helpLoading = true;
    S.about.helpError = '';
    if (S.modal && S.modal.type === 'help') renderModal();
    try {
      S.about.help = await api('GET', '/api/about/help');
    } catch (e) {
      S.about.helpError = e.message || T('帮助文件加载失败');
    }
    S.about.helpLoading = false;
    if (S.modal && S.modal.type === 'help') renderModal();
  }

  function openHelpModal() {
    openModal({ type: 'help', title: '帮助文件' });
    loadHelp(false);
  }

  async function loadChangelog(force = false) {
    if (S.about.changelogLoading) return;
    if (S.about.changelog && !force) return;
    S.about.changelogLoading = true;
    S.about.changelogError = '';
    if (S.modal && S.modal.type === 'changelog') renderModal();
    try {
      S.about.changelog = await api('GET', '/api/about/changelog');
    } catch (e) {
      S.about.changelogError = e.message || T('更新日志加载失败');
    }
    S.about.changelogLoading = false;
    if (S.modal && S.modal.type === 'changelog') renderModal();
  }

  function openChangelogModal() {
    openModal({ type: 'changelog', title: '更新日志' });
    loadChangelog(false);
  }

  function langOptionLabel(l) {
    return l.id === SYSTEM_LANG ? T(l.native) : l.native;
  }

  function updateLangPicker() {
    const langs = window.I18N_LANGS || [];
    const cur = langs.find((l) => l.id === S.langPref)
      || langs.find((l) => l.id === SYSTEM_LANG)
      || langs[0]
      || { id: 'zh-CN', native: '简体中文' };
    const resolved = langs.find((l) => l.id === S.lang);
    const btn = $('#lang-btn');
    const curEl = $('#lang-cur');
    const menu = $('#lang-menu');
    if (curEl) curEl.textContent = langOptionLabel(cur);
    if (btn) {
      const tip = cur.id === SYSTEM_LANG
        ? `${T('跟随系统')}${resolved ? ' · ' + resolved.native : ''}`
        : T('切换界面语言');
      btn.title = tip;
      btn.setAttribute('aria-label', tip);
    }
    if (!menu) return;
    menu.setAttribute('aria-label', T('语言'));
    menu.innerHTML = langs.map((l) => {
      const on = l.id === S.langPref;
      const label = langOptionLabel(l);
      return `<button type="button" class="lang-opt ${on ? 'on' : ''}" role="option" aria-selected="${on}" data-lang="${esc(l.id)}" title="${esc(label)}">
        <span class="lang-opt-name">${esc(label)}</span>${on ? `<span class="lang-check">${ICON.check}</span>` : ''}
      </button>`;
    }).join('');
  }

  function closeLangMenu() {
    const row = $('#lang-row');
    const btn = $('#lang-btn');
    const menu = $('#lang-menu');
    if (!row || !btn || !menu) return;
    menu.hidden = true;
    row.classList.remove('open');
    btn.classList.remove('open');
    btn.setAttribute('aria-expanded', 'false');
  }

  function toggleLangMenu() {
    const row = $('#lang-row');
    const btn = $('#lang-btn');
    const menu = $('#lang-menu');
    if (!row || !btn || !menu) return;
    const willOpen = menu.hidden;
    if (!willOpen) { closeLangMenu(); return; }
    closeStyleMenu();
    menu.hidden = false;
    row.classList.add('open');
    btn.classList.add('open');
    btn.setAttribute('aria-expanded', 'true');
  }

  function normalizeUiStyle(id) {
    return id === 'smooth' || id === 'light' ? id : 'default';
  }

  function isGlassUiStyle(id) {
    return id === 'smooth' || id === 'light';
  }

  function readUiStyle() {
    try { return normalizeUiStyle(localStorage.getItem(UI_STYLE_KEY)); } catch (_) { return 'default'; }
  }

  let windowCornerRetryTimer = null;
  let windowCornerRetryCount = 0;

  function syncWindowCorner(styleId) {
    const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
    if (!bridge || typeof bridge.SetWindowCornerRadius !== 'function') {
      if (!windowCornerRetryTimer && windowCornerRetryCount < 24) {
        windowCornerRetryCount++;
        windowCornerRetryTimer = setTimeout(() => {
          windowCornerRetryTimer = null;
          syncWindowCorner(S.uiStyle);
        }, 250);
      }
      return;
    }
    windowCornerRetryCount = 0;
    try {
      const ret = bridge.SetWindowCornerRadius(isGlassUiStyle(styleId) ? 24 : 0);
      if (ret && typeof ret.catch === 'function') ret.catch(() => {});
    } catch (_) { /* ignore */ }
  }

  function applyUiStyle(id, persist = true) {
    const styleId = normalizeUiStyle(id);
    S.uiStyle = styleId;
    if (styleId === 'default') delete document.body.dataset.skin;
    else document.body.dataset.skin = styleId;
    syncWindowCorner(styleId);
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute('content', styleId === 'light' ? '#e3ecf6' : styleId === 'smooth' ? '#080b18' : '#0e1016');
    if (persist) {
      try { localStorage.setItem(UI_STYLE_KEY, styleId); } catch (_) { /* ignore */ }
      // 同步一份到服务端设置，供设备同步/其他设备跟随界面主题。
      api('PUT', '/api/settings', { ui_style: styleId }).then((st) => {
        if (st && st.ui_style) S.settings = { ...(S.settings || {}), ui_style: st.ui_style };
        S.serverUiStyle = styleId;
      }).catch(() => {});
    }
    updateStylePicker();
  }

  function updateStylePicker() {
    const cur = UI_STYLES.find((s) => s.id === S.uiStyle) || UI_STYLES[0];
    const btn = $('#style-btn');
    const curEl = $('#style-cur');
    const menu = $('#style-menu');
    if (curEl) curEl.textContent = T(cur.label);
    if (btn) {
      const tip = T('界面风格');
      btn.title = tip;
      btn.setAttribute('aria-label', tip);
      btn.dataset.styleId = cur.id;
    }
    if (!menu) return;
    menu.setAttribute('aria-label', T('界面风格'));
    menu.innerHTML = UI_STYLES.map((s) => {
      const on = s.id === S.uiStyle;
      const label = T(s.label);
      const swatch = s.id === 'smooth' ? '<span class="style-swatch smooth"></span>' : s.id === 'light' ? '<span class="style-swatch light"></span>' : '<span class="style-swatch"></span>';
      return `<button type="button" class="lang-opt style-opt ${on ? 'on' : ''}" role="option" aria-selected="${on}" data-style-id="${esc(s.id)}" title="${esc(label)}">
        ${swatch}<span class="lang-opt-name">${esc(label)}</span>${on ? `<span class="lang-check">${ICON.check}</span>` : ''}
      </button>`;
    }).join('');
  }

  function closeStyleMenu() {
    const row = $('#style-row');
    const btn = $('#style-btn');
    const menu = $('#style-menu');
    if (!row || !btn || !menu) return;
    menu.hidden = true;
    row.classList.remove('open');
    btn.classList.remove('open');
    btn.setAttribute('aria-expanded', 'false');
  }

  function toggleStyleMenu() {
    const row = $('#style-row');
    const btn = $('#style-btn');
    const menu = $('#style-menu');
    if (!row || !btn || !menu) return;
    const willOpen = menu.hidden;
    if (!willOpen) { closeStyleMenu(); return; }
    closeLangMenu();
    menu.hidden = false;
    row.classList.add('open');
    btn.classList.add('open');
    btn.setAttribute('aria-expanded', 'true');
  }

  function renderSideFoot() {
    const el = $('#side-foot');
    if (!el) return;
    // 侧栏底部结构只创建一次：语言菜单和按钮常驻，定时刷新只更新统计区，
    // 避免展开下拉菜单时因为重绘 DOM 把菜单瞬间销毁。
    let stats = el.querySelector('#side-stats');
    if (!stats) {
      el.innerHTML = `<button type="button" id="side-install-btn" class="side-install-btn" hidden>
          <span class="si-ico">${ICON.install}</span><span id="side-install-label"></span>
        </button>
        <div class="lang-row style-row" id="style-row">
          <button type="button" class="lang-btn style-btn" id="style-btn" aria-haspopup="listbox" aria-expanded="false">
            <span class="lang-ico">${ICON.palette}</span>
            <span class="lang-cur" id="style-cur"></span>
            <span class="lang-chev">${ICON.chevronDown}</span>
          </button>
          <div class="lang-menu style-menu" id="style-menu" role="listbox" hidden></div>
        </div>
        <div class="lang-row" id="lang-row">
          <button type="button" class="lang-btn" id="lang-btn" aria-haspopup="listbox" aria-expanded="false">
            <span class="lang-ico">${ICON.globe}</span>
            <span class="lang-cur" id="lang-cur"></span>
            <span class="lang-chev">${ICON.chevronDown}</span>
          </button>
          <div class="lang-menu" id="lang-menu" role="listbox" hidden></div>
        </div>
        <div class="side-stats" id="side-stats"></div>`;
      stats = el.querySelector('#side-stats');
    }
    updateLangPicker();
    updateStylePicker();
    const installBtn = el.querySelector('#side-install-btn');
    if (installBtn) {
      // 安装入口收进「关于」页和安装包完成页，侧栏不再常驻按钮。
      installBtn.hidden = true;
    }
    if (!stats) return;
    const st = S.p2p.status;
    const online = st ? st.peers_online : 0;
    const cacheInfo = (S.status && S.status.cache) || { tracks: 0, bytes: 0 };
    const p2pLine = st
      ? `<div class="side-stat"><span class="dot ${online > 0 ? 'on' : ''}"></span>${T('在线节点 {n}', { n: online })}</div>`
      : `<div class="side-stat"><span class="dot"></span>${T('P2P 未启用')}</div>`;
    const localN = Number(cacheInfo.local_tracks) || 0;
    const contribPts = Number(S.p2p.contrib && S.p2p.contrib.total_points) || 0;
    stats.innerHTML = `<div class="side-stat">${T('缓存 {n} 首 · {size}', { n: cacheInfo.tracks || 0, size: fmtBytes(cacheInfo.bytes) })}</div>`
      + (localN ? `<div class="side-stat">${T('本地曲库 {n} 首', { n: localN })}</div>` : '')
      + (contribPts ? `<div class="side-stat">${T('共享贡献 {n} 积分', { n: contribPts })}</div>` : '')
      + p2pLine;
  }

  function mainScrollEl() {
    return document.querySelector('#view > .view-body');
  }

  function scrollMainTop() {
    const el = mainScrollEl();
    if (el) el.scrollTop = 0;
  }

  function captureInnerScroll(root) {
    const out = {};
    if (!root) return out;
    root.querySelectorAll('[data-scroll-key]').forEach((el) => {
      const key = el.getAttribute('data-scroll-key');
      if (key) out[key] = el.scrollTop;
    });
    return out;
  }

  function restoreInnerScroll(root, positions) {
    if (!root || !positions) return;
    root.querySelectorAll('[data-scroll-key]').forEach((el) => {
      const key = el.getAttribute('data-scroll-key');
      const top = key ? positions[key] : 0;
      if (top > 0) el.scrollTop = top;
    });
  }

  // 定时刷新状态时保留当前滚动位置，避免节点/更新等页面自动跳回顶部。
  function renderViewKeepScroll() {
    const root = $('#view');
    const el = mainScrollEl();
    const top = el ? el.scrollTop : 0;
    const inner = captureInnerScroll(root);
    renderView();
    const after = mainScrollEl();
    if (after) after.scrollTop = top;
    restoreInnerScroll($('#view'), inner);
  }

  function renderView() {
    const view = $('#view');
    if (!view) return;
    closeAllDropdowns();
    if (S.menu) closeTrackMenu();
    let html;
    switch (S.view) {
      case 'playlist': html = tplPlaylist(); break;
      case 'lists': html = tplLists(); break;
      case 'list': html = tplListView(); break;
      case 'shared': html = tplShared(); break;
      case 'shared-detail': html = tplSharedDetail(); break;
      case 'radio': html = tplRadio(); break;
      case 'history': html = tplHistory(); break;
      case 'feed': html = tplSearch(); break;
      case 'search': html = tplSearch(); break;
      case 'p2p': html = tplP2P(); break;
      case 'update': html = tplUpdate(); break;
      case 'about': html = tplAbout(); break;
      default: html = tplSearch();
    }
    view.innerHTML = html;
    syncNav();
  }

  function syncNav() {
    const active = S.view === 'playlist' ? 'search'
      : ((S.view === 'list' || S.view === 'favsongs') ? 'lists'
        : ((S.view === 'shared' || S.view === 'shared-detail') ? 'shared' : S.view));
    document.querySelectorAll('#nav button').forEach((b) => {
      b.classList.toggle('active', b.dataset.view === active);
    });
  }

  // ---------- 播放器 ----------

  function updateSeekFill(seek) {
    if (!seek) return;
    const v = Math.max(0, Math.min(1000, Number(seek.value) || 0));
    seek.style.setProperty('--p', (v / 10).toFixed(1) + '%');
  }

  function updatePlayer() {
    const cur = S.current;
    const isRadio = !!(cur && cur.kind === 'radio');
    const streamingNow = !!(cur && cur.stream && S.prep.active && !cur.hash);
    if (isRadio) {
      $('#p-cover').innerHTML = `<div class="cover-ph radio-ph">${esc(radioGlyph(cur.station || cur.track))}</div>`;
    } else {
      const cover = cur && cur.track ? cur.track.cover : '';
      $('#p-cover').innerHTML = `<div class="cover-ph">♪</div>` + (cover ? `<img src="${esc(cover)}" referrerpolicy="no-referrer" onerror="this.remove()">` : '');
    }
    $('#p-title').textContent = cur && cur.track ? cur.track.name : T('未在播放');
    $('#p-artist').textContent = cur && cur.track ? (cur.track.artist + (cur.track.album ? ' · ' + cur.track.album : '')) : T('选择一首歌开始');
    const badge = $('#p-origin');
    if (cur && cur.origin) {
      badge.hidden = false;
      badge.className = 'badge origin ' + cur.origin;
      badge.textContent = originLabel(cur);
    } else {
      badge.hidden = true;
    }
    $('#p-seek').disabled = isRadio || !cur || !cur.hash || S.prep.active;
    if (isRadio) {
      $('#p-cur').textContent = fmtTime(audio.currentTime || 0);
      $('#p-dur').textContent = T('直播');
      $('#p-seek').value = '0';
      $('#p-seek').title = T('电台为实时直播，不支持拖动进度');
    } else {
      $('#p-seek').title = '';
      if (!cur || (!cur.hash && !streamingNow) || (S.prep.active && !streamingNow)) {
        $('#p-cur').textContent = '0:00';
        $('#p-dur').textContent = cur && cur.track ? fmtTime(cur.track.duration) : '0:00';
        if (!S.prep.active) $('#p-seek').value = '0';
      } else if (streamingNow) {
        if (audio.duration && isFinite(audio.duration)) $('#p-dur').textContent = fmtTime(audio.duration);
        $('#p-cur').textContent = fmtTime(audio.currentTime || 0);
      }
    }
    const seekEl = $('#p-seek');
    if (seekEl) updateSeekFill(seekEl);
    updatePlayerProgress();
    updateNowPlaying();
    updateMiniFavUi();
    updateBarLyric();
    updateEqUi();
    if ((S.showLyric || S.miniMode) && !isRadio) ensureBarLyric();
    reportNowPlaying();
  }

  function originLabel(cur) {
    if (cur.origin === 'cache') return T('本地缓存');
    if (cur.origin === 'p2p') return T('P2P · {peer}', { peer: cur.peerName || (cur.peer || '').slice(0, 8) });
    if (cur.origin === 'online') return T('在线音源');
    if (cur.origin === 'radio') return T('电台直播');
    return '';
  }

  function updatePlayerProgress() {
    document.body.classList.toggle('is-playing', !!S.playing);
    const curStream = S.current;
    const streamingNow = !!(curStream && curStream.stream && S.prep.active && !curStream.hash);
    $('#p-play').innerHTML = (S.prep.active && !streamingNow) ? ICON.spinner : (S.playing ? ICON.pause : ICON.play);
    const cur = S.current;
    const npDisc = $('#np-disc');
    if (npDisc) npDisc.classList.toggle('playing', !!S.playing && !!cur && (!!cur.hash || cur.kind === 'radio') && (!S.prep.active || streamingNow));
    const st = $('#p-status');
    if (cur && cur.kind === 'radio') {
      if (S.prep.error) {
        st.className = 'status-text err';
        st.textContent = T(S.prep.error);
        st.title = T(S.prep.error);
      } else {
        st.className = 'status-text';
        const txt = S.radio.buffering ? T('缓冲中…') : (S.playing ? T('电台直播') : T('已暂停'));
        st.textContent = txt;
        st.title = cur.station ? `${cur.station.name} · ${cur.station.source}` : txt;
      }
      syncRadioCards();
      return;
    }
    if (S.prep.active) {
      st.className = 'status-text';
      st.textContent = phaseText(S.prep);
      st.title = S.prep.note ? T(S.prep.note) : '';
    } else if (S.prep.error) {
      st.className = 'status-text err';
      st.textContent = T(S.prep.error);
      st.title = T(S.prep.error);
    } else {
      st.className = 'status-text';
      st.textContent = S.prep.note ? T(S.prep.note) : '';
      st.title = S.prep.note ? T(S.prep.note) : '';
    }
    syncRadioCards();
  }

  function syncRadioCards() {
    const cards = document.querySelectorAll('.radio-card');
    if (!cards.length) return;
    const cur = S.current && S.current.kind === 'radio' ? S.current.stationId : null;
    cards.forEach((card) => {
      const isCur = !!cur && card.dataset.id === cur;
      card.classList.toggle('playing', isCur);
      card.classList.toggle('paused', isCur && !S.playing);
      const state = card.querySelector('.radio-state');
      if (state) state.innerHTML = isCur ? `<span class="eq ${S.playing ? '' : 'paused'}"><i></i><i></i><i></i></span>` : ICON.play;
    });
  }

  let pollToken = 0;

  // ---------- 电台直播播放 ----------

  let radioHls = null;
  let radioRetryTimer = 0;
  let radioRetryCount = 0;

  function findRadioStation(id) {
    return (S.radio.stations || []).find((st) => st.id === id) || null;
  }

  function destroyRadioHls() {
    if (radioHls) {
      const h = radioHls;
      radioHls = null;
      try { h.destroy(); } catch (_) { /* ignore */ }
    }
  }

  function stopRadioLink() {
    destroyRadioHls();
    clearTimeout(radioRetryTimer);
    radioRetryTimer = 0;
    radioRetryCount = 0;
  }

  function radioFail(station, msg) {
    destroyRadioHls();
    clearTimeout(radioRetryTimer);
    const cur = S.current;
    if (!cur || cur.kind !== 'radio' || cur.stationId !== station.id) return;
    S.radio.buffering = false;
    S.playing = false;
    S.prep = { active: false, phase: 'error', progress: 100, note: '', error: msg ? T(msg) : T('电台直播源暂时不可用') };
    updatePlayerProgress();
    toast(S.prep.error);
  }

  function radioScheduleRetry(station, delay) {
    clearTimeout(radioRetryTimer);
    S.radio.buffering = true;
    updatePlayerProgress();
    radioRetryTimer = setTimeout(() => {
      const cur = S.current;
      if (!cur || cur.kind !== 'radio' || cur.stationId !== station.id) return;
      const live = (station.mode || 'direct') === 'hls' ? !!radioHls : (!audio.error && !audio.paused);
      if (live) return;
      startRadioPlayback(station);
    }, delay);
  }

  function startRadioPlayback(station) {
    if (!station) return;
    destroyRadioHls();
    clearTimeout(radioRetryTimer);
    S.radio.buffering = true;
    if (S.current && S.current.kind === 'radio' && S.current.stationId === station.id) updatePlayerProgress();
    const enc = encodeURIComponent(station.id);
    if ((station.mode || 'direct') === 'hls') {
      const Hls = window.Hls;
      if (Hls && typeof Hls.isSupported === 'function' && Hls.isSupported()) {
        const hls = new Hls({
          enableWorker: true,
          lowLatencyMode: false,
          backBufferLength: 20,
          maxBufferLength: 20,
          maxMaxBufferLength: 40,
          manifestLoadingMaxRetry: 2,
          manifestLoadingRetryDelay: 500,
          manifestLoadingTimeOut: 8000,
          levelLoadingMaxRetry: 2,
          levelLoadingTimeOut: 8000,
          fragLoadingMaxRetry: 2,
          fragLoadingTimeOut: 12000,
        });
        radioHls = hls;
        hls.on(Hls.Events.MANIFEST_PARSED, () => {
          if (radioHls !== hls) return;
          const p = audio.play();
          if (p && p.catch) p.catch(() => {
            if (cur && cur.kind === 'radio') toast('已连接电台，点击播放按钮开始收听');
          });
        });
        hls.on(Hls.Events.ERROR, (_, data) => {
          if (!radioHls || radioHls !== hls) return;
          if (!data || !data.fatal) return;
          const cur = S.current;
          if (!cur || cur.kind !== 'radio' || cur.stationId !== station.id) return;
          destroyRadioHls();
          radioRetryCount++;
          if (radioRetryCount <= 1) radioScheduleRetry(station, 900);
          else radioFail(station, '电台直播源暂时不可用，请切换其他电台或稍后重试');
        });
        hls.attachMedia(audio);
        hls.loadSource(`/api/radio/hls/${enc}/index.m3u8?t=${Date.now()}`);
        return;
      }
      if (audio.canPlayType('application/vnd.apple.mpegurl')) {
        audio.src = `/api/radio/hls/${enc}/index.m3u8?t=${Date.now()}`;
        audio.load();
        const p = audio.play();
        if (p && p.catch) p.catch(() => {});
        return;
      }
      radioFail(station, '当前环境不支持 HLS 电台直播');
      return;
    }
    // direct：服务端按候选线路自动回退并以音频流持续输出
    audio.src = `/api/radio/stream/${enc}?t=${Date.now()}`;
    audio.load();
    const p = audio.play();
    if (p && p.catch) p.catch((e) => {
      if (e && e.name === 'NotAllowedError') toast('已连接电台，点击播放按钮开始收听');
    });
  }

  function resumeRadio() {
    const cur = S.current;
    if (!cur || cur.kind !== 'radio') return;
    const station = cur.station || findRadioStation(cur.stationId);
    if (!station) return;
    S.prep.error = '';
    const needReload = !!audio.error || !audio.currentSrc || ((station.mode || 'direct') === 'hls' && !radioHls);
    if (needReload) {
      radioRetryCount = 0;
      startRadioPlayback(station);
    } else {
      S.radio.buffering = true;
      updatePlayerProgress();
      const p = audio.play();
      if (p && p.catch) p.catch((e) => {
        if (e && e.name === 'NotAllowedError') toast('点击播放按钮开始收听');
      });
    }
  }

  function playRadio(id) {
    const station = findRadioStation(id)
      || (S.current && S.current.kind === 'radio' && S.current.stationId === id ? S.current.station : null);
    if (!station) return;
    const cur = S.current;
    if (cur && cur.kind === 'radio' && cur.stationId === id) {
      if (audio.paused) resumeRadio();
      else audio.pause();
      return;
    }
    pollToken++;
    stopRadioLink();
    audio.pause();
    audio.removeAttribute('src');
    audio.load();
    S.queue = [];
    S.queueIndex = 0;
    S.prep = { active: false, phase: 'done', progress: 100, note: '', error: '' };
    S.playing = false;
    S.lyric = { key: null, loading: false, error: '', lines: [], idx: -1, lockedUntil: 0 };
    S.comment = { key: null, loading: false, error: '', data: null };
    S.radio.currentId = id;
    S.radio.buffering = true;
    const track = {
      key: 'radio:' + station.id,
      name: station.name,
      artist: radioMeta(station) || T('电台直播'),
      album: '',
      cover: '',
      duration: 0,
    };
    S.current = { kind: 'radio', stationId: station.id, station, track, hash: '', ext: '', origin: 'radio', peer: '', peerName: '' };
    updatePlayer();
    syncRadioCards();
    startRadioPlayback(station);
  }

  function handleRadioAudioError() {
    const cur = S.current;
    if (!cur || cur.kind !== 'radio') return;
    if (!audio.error) return;
    if (!audio.getAttribute('src')) return;
    const station = cur.station || findRadioStation(cur.stationId);
    if (!station) return;
    if ((station.mode || 'direct') === 'hls' && radioHls) return; // HLS 错误由 hls.js 事件处理
    radioRetryCount++;
    if (radioRetryCount <= 2) radioScheduleRetry(station, 1000 * radioRetryCount);
    else radioFail(station, '电台直播源暂时无法连接，请切换其他电台或稍后重试');
  }

  // ---------- 播放状态持久化 / 续播 / 淡入淡出 / 下一首预热 ----------
  const PLAYER_STATE_KEY = 'musicnet.playerState.v1';
  const POSITIONS_KEY = 'musicnet.positions.v1';
  let baseVolume = 0.8;
  let fadeFactor = 1;
  let fadeTimer = 0;
  let crossfadeArmed = false;
  let lastPosSaveAt = 0;
  let lastStateSaveAt = 0;

  function loadPositions() {
    try {
      const raw = JSON.parse(localStorage.getItem(POSITIONS_KEY) || '{}');
      if (raw && typeof raw === 'object') {
        const out = {};
        Object.keys(raw).slice(-300).forEach((k) => { const v = Number(raw[k]); if (v > 3 && isFinite(v)) out[k] = v; });
        S.positions = out;
      }
    } catch (_) { S.positions = {}; }
  }

  function persistPositions() {
    try { localStorage.setItem(POSITIONS_KEY, JSON.stringify(S.positions || {})); } catch (_) { /* ignore */ }
    lastPosSaveAt = Date.now();
  }

  function rememberCurrentPosition(force = false) {
    const cur = S.current;
    if (!cur || !cur.track || cur.kind === 'radio' || !cur.hash || S.prep.active) return;
    const t = Number(audio.currentTime) || 0;
    const dur = Number(audio.duration) || Number(cur.track.duration) || 0;
    if (t > 3 && (!dur || t < dur - 4)) S.positions[cur.track.key] = Math.round(t);
    else if (dur && t >= dur - 4) delete S.positions[cur.track.key];
    if (force || Date.now() - lastPosSaveAt > 2000) persistPositions();
  }

  function savePlayerState() {
    try {
      const queue = (S.queue || []).slice(0, 300);
      const cur = S.current && S.current.track ? S.current.track : null;
      localStorage.setItem(PLAYER_STATE_KEY, JSON.stringify({
        queue, queueIndex: S.queueIndex, current: cur,
        savedAt: Date.now(),
      }));
      lastStateSaveAt = Date.now();
    } catch (_) { /* ignore */ }
  }

  function restorePlayerState() {
    try {
      const raw = JSON.parse(localStorage.getItem(PLAYER_STATE_KEY) || 'null');
      if (!raw || !Array.isArray(raw.queue)) return;
      const queue = raw.queue.filter((t) => t && t.key);
      if (!queue.length) return;
      S.queue = queue;
      S.queueIndex = Math.max(0, Math.min(queue.length - 1, Number(raw.queueIndex) || 0));
      const cur = raw.current && queue.find((t) => t.key === raw.current.key) ? raw.current : queue[S.queueIndex];
      if (cur) {
        S.current = { track: cur, hash: '', ext: '', origin: '', peer: '', peerName: '', stream: false, streamGen: 0 };
        S.prep = { active: false, phase: '', progress: 0, note: T('已恢复上次播放队列，点击播放继续'), error: '' };
      }
    } catch (_) { /* ignore */ }
  }

  function applyPendingSeek() {
    const ps = S.pendingSeek;
    const cur = S.current;
    if (!ps || ps.applied || !cur || !cur.track || cur.track.key !== ps.key) return;
    if (!audio.src || audio.readyState < 1) return;
    const dur = Number(audio.duration) || 0;
    if (dur > 0 && dur <= ps.pos + 4) { S.pendingSeek = null; delete S.positions[ps.key]; persistPositions(); return; }
    if (dur > 0 && ps.pos < dur - 2) {
      try {
        audio.currentTime = ps.pos;
        ps.applied = true;
        toast(T('已从上次播放位置继续（{time}）', { time: fmtTime(ps.pos) }));
      } catch (_) { /* ignore */ }
    }
  }

  function applyFadeVolume() {
    const v = Math.max(0, Math.min(1, baseVolume * fadeFactor));
    try { audio.volume = v; } catch (_) { /* ignore */ }
  }

  let miniVolOsdTimer = 0;
  function updateMuteBtn() {
    const b = $('#p-mute');
    if (b) b.innerHTML = (audio.muted || audio.volume === 0) ? ICON.mute : ICON.vol;
  }
  function showMiniVolumeOsd() {
    const osd = $('#mini-vol-osd');
    if (!osd) return;
    const val = Math.round(baseVolume * 100);
    const fill = $('#mini-vol-fill');
    if (fill) fill.style.width = val + '%';
    const num = $('#mini-vol-val');
    if (num) num.textContent = val + '%';
    osd.hidden = false;
    if (miniVolOsdTimer) clearTimeout(miniVolOsdTimer);
    miniVolOsdTimer = setTimeout(() => { osd.hidden = true; miniVolOsdTimer = 0; }, 1400);
  }
  function setBaseVolume(v, opts = {}) {
    baseVolume = Math.max(0, Math.min(1, Number(v) || 0));
    const vol = $('#p-vol');
    if (vol) vol.value = String(Math.round(baseVolume * 100));
    audio.muted = false;
    applyFadeVolume();
    updateMuteBtn();
    if (opts.osd) showMiniVolumeOsd();
  }
  function adjustVolume(delta, showOsd) {
    setBaseVolume(Math.round((baseVolume * 100 + delta)) / 100, { osd: !!showOsd });
  }
  function togglePlayPause() {
    if (S.prep.active) return;
    if (S.current && S.current.kind === 'radio') {
      if (audio.paused) resumeRadio(); else audio.pause();
      return;
    }
    if (!S.current || !S.current.hash) {
      if (S.queue.length) playTrack(S.queue[Math.max(0, S.queueIndex)], S.queue);
      return;
    }
    if (audio.paused) audio.play().catch((e) => toast(T('播放失败：{msg}', { msg: (e.message || T('未知错误')) })));
    else audio.pause();
  }

  function fadeTo(target, ms, done) {
    if (fadeTimer) clearInterval(fadeTimer);
    const from = fadeFactor;
    const t0 = Date.now();
    const dur = Math.max(60, ms || 200);
    fadeTimer = setInterval(() => {
      const p = Math.min(1, (Date.now() - t0) / dur);
      fadeFactor = from + (target - from) * p;
      applyFadeVolume();
      if (p >= 1) {
        clearInterval(fadeTimer); fadeTimer = 0;
        if (typeof done === 'function') done();
      }
    }, 40);
  }

  function nextQueueTrack() {
    const n = S.queue.length;
    if (!n) return null;
    const mode = S.playMode || 'repeat';
    if (mode === 'single') return null;
    if (mode === 'order') return S.queueIndex + 1 < n ? S.queue[S.queueIndex + 1] : null;
    if (mode === 'shuffle') return S.queue[shuffleIndex()];
    return S.queue[(S.queueIndex + 1) % n];
  }

  function prefetchNextTrack() {
    const next = nextQueueTrack();
    if (!next || !next.key) return;
    if (S.current && S.current.track && next.key === S.current.track.key) return;
    if (S.prefetchKey === next.key) return;
    S.prefetchKey = next.key;
    api('POST', '/api/prepare', { key: next.key }).catch(() => {
      if (S.prefetchKey === next.key) S.prefetchKey = '';
    });
  }

  function startCrossfade() {
    if (crossfadeArmed || !S.fadeSec) return;
    crossfadeArmed = true;
    const sec = Number(S.fadeSec) || 0;
    fadeTo(0, sec * 1000, () => {
      crossfadeArmed = false;
      fadeFactor = 0.15;
      applyFadeVolume();
      nextTrack(true);
    });
  }

  async function playTrack(track, queue, opts) {
    if (!track) return;
    opts = opts || {};
    rememberCurrentPosition(true);
    // 由「无法播放自动跳过」触发的下一首要保留连续失败计数，避免整张歌单都不可用时无限循环。
    if (!opts.keepFailStreak) S.failStreak = 0;
    if (fadeTimer) { clearInterval(fadeTimer); fadeTimer = 0; }
    crossfadeArmed = false;
    if (!opts.keepFade) { fadeFactor = 1; applyFadeVolume(); }
    stopRadioLink();
    S.radio.buffering = false;
    S.radio.currentId = null;
    if (queue && queue.length) {
      S.queue = queue.slice();
      S.queueIndex = Math.max(0, queue.findIndex((t) => t.key === track.key));
    } else if (!S.queue.some((t) => t.key === track.key)) {
      S.queue = [track];
      S.queueIndex = 0;
    }
    const resumePos = (!opts.autoNext && !opts.keepFailStreak) ? (Number(S.positions[track.key]) || 0) : 0;
    S.pendingSeek = resumePos > 3 ? { key: track.key, pos: resumePos, applied: false } : null;
    S.current = { track, hash: '', ext: '', origin: '', peer: '', peerName: '', stream: false, streamGen: 0 };
    S.prep = { active: true, phase: 'queued', progress: 0, note: '', error: '' };
    S.playing = false;
    savePlayerState();
    audio.pause();
    audio.removeAttribute('src');
    audio.load();
    renderViewKeepScroll();
    updatePlayer();
    const token = ++pollToken;
    try {
      const { jobId } = await api('POST', '/api/prepare', { key: track.key });
      pollJob(token, jobId, track);
    } catch (e) {
      if (token === pollToken) prepFail(e.message);
    }
  }

  async function pollJob(token, jobId, track) {
    let seenGen = 0;
    let streamStarted = false;
    while (token === pollToken) {
      await sleep(220);
      if (token !== pollToken) return;
      let job;
      try {
        job = await api('GET', '/api/prepare/' + jobId);
      } catch (e) {
        if (token === pollToken) prepFail(e.message);
        return;
      }
      if (token !== pollToken) return;
      if (job.state === 'running') {
        S.prep = { active: true, phase: job.phase, progress: job.progress, note: job.note || '', error: '' };
        // 后端已开始返回音频字节：立即切到边下边播地址，不再等整首下载完。
        if (job.stream_gen && job.stream_gen !== seenGen) {
          const firstStream = !streamStarted;
          const wasPlaying = S.playing;
          seenGen = job.stream_gen;
          streamStarted = true;
          S.current = { track, hash: '', ext: '', origin: '', peer: '', peerName: '', stream: true, streamGen: seenGen };
          audio.src = `/api/stream/${jobId}?gen=${seenGen}`;
          renderViewKeepScroll();
          updatePlayer();
          if (firstStream || wasPlaying) audio.play().catch(() => {});
        }
        updatePlayerProgress();
        continue;
      }
      if (job.state === 'error') {
        prepFail(job.error || T('播放失败'), job.note);
        return;
      }
      // done
      S.failStreak = 0;
      S.prep = { active: false, phase: 'done', progress: 100, note: job.note || '', error: '' };
      S.current = { track, hash: job.hash, ext: job.ext, origin: job.origin, peer: job.peer || '', peerName: job.peer_name || '', stream: streamStarted, streamGen: seenGen };
      track.cached = true;
      renderViewKeepScroll();
      updatePlayer();
      if (!streamStarted) {
        audio.src = '/api/audio/' + job.hash;
        try {
          await audio.play();
        } catch (e) {
          toast('准备完成，点击播放按钮开始播放');
        }
      }
      api('POST', '/api/history', { key: track.key }).then(() => {
        if (S.view === 'history') loadHistory();
      }).catch(() => {});
      const peerLabel = job.peer_name || (job.peer || '').slice(0, 8);
      if (job.origin === 'p2p' && job.cross_source) toast(T('从节点 {peer} 跨源命中同曲缓存，已加入本地缓存并做种', { peer: peerLabel }));
      else if (job.origin === 'p2p') toast(T('从节点 {peer} 取回，已加入本地缓存并做种', { peer: peerLabel }));
      else if (job.origin === 'cache' && job.note) toast(T(job.note));
      else if (job.origin === 'online' && job.fallback) {
        const pn = ((S.platforms || []).find((p) => p.id === job.fallback) || {}).name || job.fallback;
        toast(T('原音源暂不可用，已自动改用{source}音源', { source: pn }));
      } else if (job.note) toast('P2P 未命中，已切换在线音源');
      // 刷新侧栏缓存统计
      refreshStatus();
      return;
    }
  }

  function prepFail(msg, note) {
    const err = msg ? T(msg) : T('播放失败');
    const failedTrack = S.current && S.current.track;
    const failedName = failedTrack && failedTrack.name ? failedTrack.name : T('这首歌');
    S.prep = { active: false, phase: 'error', progress: 100, note: note || '', error: err };
    S.playing = false;
    updatePlayerProgress();
    reportNowPlaying();
    const n = Array.isArray(S.queue) ? S.queue.length : 0;
    if (n > 1) {
      S.failStreak = (S.failStreak || 0) + 1;
      if (S.failStreak < n) {
        const advanced = nextTrack(true, { keepFailStreak: true, forceAdvance: true });
        if (advanced) {
          toast(T('「{name}」无法播放，已自动跳到下一首', { name: failedName }));
          return;
        }
      } else {
        toast(T('当前歌单里的歌曲都无法播放，已停止'));
        return;
      }
    }
    toast(err);
  }

  function shuffleIndex() {
    const n = S.queue.length;
    if (n <= 1) return 0;
    let r = S.queueIndex;
    for (let k = 0; k < 24 && r === S.queueIndex; k++) r = Math.floor(Math.random() * n);
    if (r === S.queueIndex) r = (S.queueIndex + 1) % n;
    return r;
  }

  function nextTrack(auto, opts) {
    opts = opts || {};
    if (S.current && S.current.kind === 'radio') return false;
    const n = S.queue.length;
    if (!n) return false;
    const mode = S.playMode || 'repeat';
    // 单曲循环：播完自动从头重播，不重新准备音频；因无法播放而跳过时按列表循环处理。
    const effectiveMode = (opts.forceAdvance && mode === 'single') ? 'repeat' : mode;
    const nextOpts = { keepFailStreak: !!opts.keepFailStreak, autoNext: true, keepFade: fadeFactor < 1 };
    if (auto && effectiveMode === 'single') {
      if (S.current && S.current.hash && !S.prep.active) {
        try { audio.currentTime = 0; } catch (_) { /* ignore */ }
        audio.play().catch(() => {});
      }
      return false;
    }
    if (effectiveMode === 'shuffle') {
      const i = shuffleIndex();
      if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, nextOpts); return true; }
      return false;
    }
    if (effectiveMode === 'order') {
      // 顺序播放：依次往下，到末尾自动停止；手动点下一首在末尾不动作
      for (let i = S.queueIndex + 1; i < n; i++) {
        if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, { ...nextOpts, autoNext: true }); return true; }
      }
      if (auto) { S.playing = false; updatePlayerProgress(); refreshPlayingRows(); }
      return false;
    }
    // repeat（列表循环）以及 single 模式下手动点下一首：环绕到下一首
    for (let k = 1; k <= n; k++) {
      const i = (S.queueIndex + k) % n;
      if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, { ...nextOpts, autoNext: true }); return true; }
    }
    return false;
  }

  function prevTrack() {
    if (S.current && S.current.kind === 'radio') return;
    const n = S.queue.length;
    if (!n) return;
    if (audio.currentTime > 3 && S.current && S.current.hash) {
      audio.currentTime = 0;
      return;
    }
    const mode = S.playMode || 'repeat';
    if (mode === 'shuffle') {
      const i = shuffleIndex();
      if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, { autoNext: true, keepFade: fadeFactor < 1 }); }
      return;
    }
    if (mode === 'order') {
      for (let i = S.queueIndex - 1; i >= 0; i--) {
        if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, { autoNext: true, keepFade: fadeFactor < 1 }); return; }
      }
      return;
    }
    for (let k = 1; k <= n; k++) {
      const i = (S.queueIndex - k + n) % n;
      if (S.queue[i]) { S.queueIndex = i; playTrack(S.queue[i], S.queue, { autoNext: true, keepFade: fadeFactor < 1 }); return; }
    }
  }

  // ---------- 播放模式 ----------

  function setPlayMode(mode, persist = true) {
    if (!PLAY_MODES[mode]) mode = 'repeat';
    S.playMode = mode;
    const btn = $('#p-mode');
    if (btn) {
      btn.innerHTML = PLAY_MODES[mode].icon();
      btn.dataset.mode = mode;
      btn.title = T('播放模式：{mode}（点击切换）', { mode: T(PLAY_MODES[mode].label) });
    }
    if (persist) {
      try { localStorage.setItem('musicnet.playMode', mode); } catch (_) { /* ignore */ }
    }
  }

  function cyclePlayMode() {
    const i = PLAY_MODE_ORDER.indexOf(S.playMode);
    const next = PLAY_MODE_ORDER[(i + 1) % PLAY_MODE_ORDER.length];
    setPlayMode(next);
    toast(T('播放模式：{mode}', { mode: T(PLAY_MODES[next].label) }));
  }

  // ---------- 底栏歌词开关 ----------

  function setShowLyric(on, persist = true) {
    S.showLyric = !!on;
    if (persist) {
      try { localStorage.setItem('musicnet.showLyric', S.showLyric ? '1' : '0'); } catch (_) { /* ignore */ }
      toast(S.showLyric ? '底栏歌词已开启' : '底栏歌词已关闭');
    }
    updateBarLyric();
    if (S.showLyric) ensureBarLyric();
  }

  function applyMiniPin() {
    try {
      const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
      if (bridge && typeof bridge.SetMiniPinned === 'function') {
        const p = bridge.SetMiniPinned(!!S.miniPinned);
        if (p && p.catch) p.catch(() => {});
      }
    } catch (_) { /* 浏览器模式无窗口置顶 */ }
  }

  function saveMiniGeometry() {
    const rt = window.runtime;
    if (!rt || typeof rt.WindowGetSize !== 'function') return;
    try {
      const sizeP = Promise.resolve(rt.WindowGetSize());
      const posP = typeof rt.WindowGetPosition === 'function' ? Promise.resolve(rt.WindowGetPosition()).catch(() => null) : Promise.resolve(null);
      Promise.all([sizeP, posP]).then(([sz, pos]) => {
        if (!sz || !sz.w || !sz.h) return;
        const g = { w: Math.round(sz.w), h: Math.round(sz.h) };
        if (pos && Number.isFinite(Number(pos.x)) && Number.isFinite(Number(pos.y))) {
          g.x = Math.round(pos.x);
          g.y = Math.round(pos.y);
        }
        try { localStorage.setItem('musicnet.miniGeom', JSON.stringify(g)); } catch (_) { /* ignore */ }
      }).catch(() => {});
    } catch (_) { /* ignore */ }
  }

  function restoreMiniGeometry() {
    let g = null;
    try { g = JSON.parse(localStorage.getItem('musicnet.miniGeom') || 'null'); } catch (_) { g = null; }
    if (!g) return;
    const rt = window.runtime;
    if (!rt) return;
    const w = Math.max(360, Math.min(1200, Math.round(Number(g.w) || 520)));
    const h = Math.max(120, Math.min(500, Math.round(Number(g.h) || 136)));
    if (typeof rt.WindowSetSize === 'function') {
      try {
        const p = rt.WindowSetSize(w, h);
        if (p && p.catch) p.catch(() => {});
      } catch (_) { /* ignore */ }
    }
    const x = Number(g.x), y = Number(g.y);
    if (Number.isFinite(x) && Number.isFinite(y) && typeof rt.WindowSetPosition === 'function') {
      const maxX = Math.max(0, (window.screen.availWidth || 1920) - 120);
      const maxY = Math.max(0, (window.screen.availHeight || 1080) - 80);
      const cx = Math.max(0, Math.min(maxX, Math.round(x)));
      const cy = Math.max(0, Math.min(maxY, Math.round(y)));
      try {
        const p = rt.WindowSetPosition(cx, cy);
        if (p && p.catch) p.catch(() => {});
      } catch (_) { /* ignore */ }
    }
  }

  function setMiniMode(on, persist = true) {
    const wasMini = S.miniMode;
    S.miniMode = !!on;
    document.body.classList.toggle('mini-mode', S.miniMode);
    if (wasMini && !S.miniMode) saveMiniGeometry();
    const btn = $('#p-mini');
    if (btn) {
      btn.classList.toggle('on', S.miniMode);
      btn.title = S.miniMode ? T('退出迷你 / 桌面歌词模式') : T('迷你 / 桌面歌词模式');
    }
    if (persist) {
      try { localStorage.setItem('musicnet.miniMode', S.miniMode ? '1' : '0'); } catch (_) { /* ignore */ }
    }
    let movePromise = null;
    try {
      const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
      if (bridge && typeof bridge.SetMiniMode === 'function') {
        movePromise = bridge.SetMiniMode(S.miniMode);
        if (movePromise && movePromise.catch) movePromise.catch(() => {});
      }
    } catch (_) { /* 浏览器模式只切换界面布局 */ }
    if (S.miniMode) {
      ensureBarLyric();
      Promise.resolve(movePromise).then(() => {
        if (!S.miniMode) return;
        applyMiniPin();
        restoreMiniGeometry();
      }).catch(() => {});
    } else {
      const osd = $('#mini-vol-osd');
      if (osd) osd.hidden = true;
    }
    updateBarLyric();
  }

  // 开关打开时确保当前曲目歌词已开始加载（命中缓存则立即显示）
  function ensureBarLyric() {
    const cur = S.current, tr = cur && cur.track;
    if (!(S.showLyric || S.miniMode) || !tr || cur.kind === 'radio') return;
    const ly = S.lyric;
    if (ly && ly.key === tr.key && (ly.loading || ly.lines.length || ly.error)) return;
    loadLyric(tr.key);
  }

  // 刷新底栏歌词按钮状态与当前歌词行（随播放进度同步）
  function updateBarLyric() {
    const btn = $('#p-lrc');
    if (btn) {
      btn.classList.toggle('on', !!S.showLyric);
      btn.setAttribute('aria-pressed', S.showLyric ? 'true' : 'false');
      btn.title = S.showLyric ? T('底栏歌词：已开启（点击关闭）') : T('底栏歌词：已关闭（点击显示）');
    }
    const el = $('#p-lyric');
    if (!el) return;
    const nextEl = $('#p-lyric-next');
    const hideNext = () => {
      if (!nextEl) return;
      if (!nextEl.hidden) nextEl.hidden = true;
      if (nextEl.textContent) nextEl.textContent = '';
    };
    const cur = S.current, tr = cur && cur.track;
    const hide = () => {
      if (!el.hidden) el.hidden = true;
      if (el.textContent) el.textContent = '';
      el.title = '';
      hideNext();
    };
    if (!(S.showLyric || S.miniMode) || !tr || cur.kind === 'radio') { hide(); return; }
    const ly = S.lyric;
    if (!ly || ly.key !== tr.key) { hide(); return; }
    if (ly.loading) {
      if (el.hidden) el.hidden = false;
      const loadingTxt = T('歌词加载中…');
      if (el.textContent !== loadingTxt) el.textContent = loadingTxt;
      el.title = '';
      hideNext();
      return;
    }
    if (ly.error || !ly.lines.length) { hide(); return; }
    const t = cur.hash && !S.prep.active ? (audio.currentTime || 0) : 0;
    const idx = lyricIndexAt(ly.lines, t);
    const curIdx = idx >= 0 ? idx : 0;
    const line = ly.lines[curIdx];
    if (!line) { hide(); return; }
    if (el.hidden) el.hidden = false;
    if (el.textContent !== line.text) el.textContent = line.text;
    el.title = line.text;
    if (nextEl) {
      const nextLine = S.miniMode ? ly.lines[curIdx + 1] : null;
      if (nextLine && nextLine.text) {
        if (nextEl.hidden) nextEl.hidden = false;
        if (nextEl.textContent !== nextLine.text) nextEl.textContent = nextLine.text;
        nextEl.title = nextLine.text;
      } else {
        hideNext();
      }
    }
  }

  // ---------- 音效模式：Web Audio 10 段均衡器 ----------

  let eqCtx = null, eqSource = null, eqPreamp = null, eqFilters = [], eqComp = null;

  function applyNormGraph() {
    if (!eqComp) return;
    const now = eqCtx ? eqCtx.currentTime : 0;
    const on = !!S.normEnabled;
    const conf = on
      ? { threshold: -24, knee: 18, ratio: 3.5, attack: 0.008, release: 0.24 }
      : { threshold: 0, knee: 0, ratio: 1, attack: 0.003, release: 0.25 };
    Object.keys(conf).forEach((k) => {
      try { eqComp[k].setTargetAtTime(conf[k], now, 0.03); } catch (_) { try { eqComp[k].value = conf[k]; } catch (_e) { /* ignore */ } }
    });
    if (eqPreamp) {
      const target = on ? 0.96 : (normalizedEqPreset(S.eqPreset) === 'off' ? 1 : 0.88);
      try { eqPreamp.gain.setTargetAtTime(target, now, 0.03); } catch (_) { eqPreamp.gain.value = target; }
    }
  }

  function setNorm(on, persist = true, quiet = false) {
    S.normEnabled = !!on;
    if (S.normEnabled) {
      const ctx = ensureEqGraph();
      if (!ctx) {
        S.normEnabled = false;
        if (!quiet) toast(T('当前环境不支持响度均衡'));
      } else {
        applyNormGraph();
      }
    } else if (eqComp) {
      applyNormGraph();
    }
    if (persist) {
      try { localStorage.setItem('musicnet.normEnabled', S.normEnabled ? '1' : '0'); } catch (_) { /* ignore */ }
    }
    updateEqUi();
    if (!quiet) toast(S.normEnabled ? T('响度均衡已开启') : T('响度均衡已关闭'));
  }

  function setFadeSec(sec, persist = true, quiet = false) {
    const v = [0, 3, 5].includes(Number(sec)) ? Number(sec) : 0;
    S.fadeSec = v;
    if (persist) {
      try { localStorage.setItem('musicnet.fadeSec', String(v)); } catch (_) { /* ignore */ }
    }
    updateEqUi();
    if (!quiet) toast(v ? T('淡入淡出衔接：{n} 秒', { n: v }) : T('淡入淡出衔接已关闭'));
  }

  function cycleFadeSec() {
    const order = [0, 3, 5];
    const next = order[(order.indexOf(Number(S.fadeSec) || 0) + 1) % order.length];
    setFadeSec(next);
  }

  function playExtrasHtml(card) {
    const fadeLabel = Number(S.fadeSec) ? T('{n} 秒', { n: S.fadeSec }) : T('关闭');
    const rows = [
      ['norm', T('响度均衡'), S.normEnabled ? T('已开启') : T('关闭'), !!S.normEnabled],
      ['fade', T('淡入淡出衔接'), fadeLabel, !!Number(S.fadeSec)],
    ];
    if (card) {
      return `<div class="np-extras">${rows.map(([id, name, val, on]) => `<button type="button" class="eq-card eq-extra${on ? ' on' : ''}" data-play-opt="${id}" aria-pressed="${on}">
        <span class="eq-card-head"><span>${esc(name)}</span><span class="eq-extra-val">${esc(val)}</span></span>
        ${on ? `<span class="eq-card-check">${ICON.check}</span>` : ''}
      </button>`).join('')}</div>`;
    }
    return `<div class="eq-menu-group-title">${T('播放增强')}</div>` + rows.map(([id, name, val, on]) => `<button type="button" class="eq-opt eq-extra${on ? ' on' : ''}" role="option" aria-selected="${on}" data-play-opt="${id}">
      <span class="eq-opt-name">${esc(name)}</span><span class="eq-extra-val">${esc(val)}</span>${on ? `<span class="eq-check">${ICON.check}</span>` : ''}
    </button>`).join('');
  }

  function ensureEqGraph() {
    if (eqCtx) {
      resumeEqAudio();
      return eqCtx;
    }
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) return null;
    try {
      eqCtx = new AC();
      eqSource = eqCtx.createMediaElementSource(audio);
      eqPreamp = eqCtx.createGain();
      eqPreamp.gain.value = 1;
      eqFilters = EQ_BANDS.map((freq) => {
        const f = eqCtx.createBiquadFilter();
        f.type = 'peaking';
        f.frequency.value = freq;
        f.Q.value = 1.1;
        f.gain.value = 0;
        return f;
      });
      eqSource.connect(eqPreamp);
      let prev = eqPreamp;
      eqFilters.forEach((f) => { prev.connect(f); prev = f; });
      eqComp = eqCtx.createDynamicsCompressor();
      eqComp.threshold.value = 0;
      eqComp.knee.value = 0;
      eqComp.ratio.value = 1;
      eqComp.attack.value = 0.003;
      eqComp.release.value = 0.25;
      prev.connect(eqComp);
      eqComp.connect(eqCtx.destination);
      applyNormGraph();
      resumeEqAudio();
      return eqCtx;
    } catch (_) {
      try { if (eqSource) eqSource.disconnect(); } catch (_e) { /* ignore */ }
      try { if (eqCtx && eqCtx.close) eqCtx.close(); } catch (_e) { /* ignore */ }
      eqCtx = null; eqSource = null; eqPreamp = null; eqFilters = []; eqComp = null;
      return null;
    }
  }

  function resumeEqAudio() {
    if (eqCtx && eqCtx.state === 'suspended') eqCtx.resume().catch(() => {});
  }

  function normalizedEqPreset(p) {
    return EQ_PRESETS[p] ? p : 'off';
  }

  function setEqPreset(preset, persist = true, quiet = false) {
    preset = normalizedEqPreset(preset);
    if (preset !== 'off' || eqCtx) {
      const ctx = ensureEqGraph();
      if (!ctx && preset !== 'off') {
        preset = 'off';
        if (!quiet) toast(T('当前环境不支持音效模式'));
      }
      if (ctx) {
        const def = EQ_PRESETS[preset];
        const now = ctx.currentTime;
        def.gains.forEach((g, i) => {
          const f = eqFilters[i];
          if (!f) return;
          try { f.gain.setTargetAtTime(g, now, 0.025); } catch (_) { f.gain.value = g; }
        });
        if (eqPreamp) {
          const pre = preset === 'off' ? (S.normEnabled ? 0.96 : 1) : 0.88;
          try { eqPreamp.gain.setTargetAtTime(pre, now, 0.025); } catch (_) { eqPreamp.gain.value = pre; }
        }
        applyNormGraph();
      }
    }
    S.eqPreset = preset;
    if (persist) {
      try { localStorage.setItem('musicnet.eqPreset', preset); } catch (_) { /* ignore */ }
    }
    updateEqUi();
    if (!quiet) toast(T('音效模式：{mode}', { mode: T(EQ_PRESETS[preset].label) }));
  }

  function eqBarsHtml(gains) {
    return `<div class="eq-bars">${EQ_BANDS.map((_, i) => {
      const g = Number(gains[i]) || 0;
      const h = Math.max(2, Math.min(14, Math.abs(g) * 2));
      const side = g >= 0 ? 'bottom:50%' : 'top:50%';
      return `<span class="eq-bar"><i style="height:${h}px;${side};opacity:${g === 0 ? 0.22 : 0.85}"></i></span>`;
    }).join('')}</div>`;
  }

  function renderEqMenu() {
    const menu = $('#eq-menu');
    if (!menu) return;
    const cur = normalizedEqPreset(S.eqPreset);
    menu.innerHTML = `<div class="eq-menu-title">${esc(T('音效模式'))}</div>` + EQ_PRESET_ORDER.map((id) => {
      const def = EQ_PRESETS[id];
      const on = id === cur;
      return `<button type="button" class="eq-opt${on ? ' on' : ''}" role="option" aria-selected="${on}" data-eq-preset="${esc(id)}">
        <span class="eq-opt-name">${esc(T(def.label))}</span>${on ? `<span class="eq-check">${ICON.check}</span>` : ''}
      </button>`;
    }).join('') + playExtrasHtml(false);
  }

  function renderNapEq() {
    const box = $('#np-eq');
    if (!box) return;
    const cur = normalizedEqPreset(S.eqPreset);
    box.innerHTML = playExtrasHtml(true) + EQ_PRESET_ORDER.map((id) => {
      const def = EQ_PRESETS[id];
      const on = id === cur;
      return `<button type="button" class="eq-card${on ? ' on' : ''}" data-eq-preset="${esc(id)}" aria-pressed="${on}">
        <span class="eq-card-head"><span>${esc(T(def.label))}</span><span class="eq-card-check">${ICON.check}</span></span>
        ${eqBarsHtml(def.gains)}
      </button>`;
    }).join('');
  }

  function updateEqUi() {
    const cur = normalizedEqPreset(S.eqPreset);
    const def = EQ_PRESETS[cur];
    const btn = $('#p-eq');
    if (btn) {
      if (!btn.innerHTML) btn.innerHTML = ICON.eq;
      btn.classList.toggle('on', cur !== 'off');
      btn.setAttribute('aria-pressed', cur !== 'off' ? 'true' : 'false');
      btn.title = T('音效模式：{mode}（点击选择）', { mode: T(def.label) });
    }
    renderEqMenu();
    renderNapEq();
  }

  function openEqMenu() {
    const menu = $('#eq-menu');
    if (!menu) return;
    closeAllDropdowns();
    closeLangMenu();
    if (S.menu) closeTrackMenu();
    renderEqMenu();
    menu.hidden = false;
    const btn = $('#p-eq');
    if (btn) {
      btn.classList.add('open');
      btn.setAttribute('aria-expanded', 'true');
    }
  }

  function closeEqMenu() {
    const menu = $('#eq-menu');
    if (menu && !menu.hidden) menu.hidden = true;
    const btn = $('#p-eq');
    if (btn) {
      btn.classList.remove('open');
      btn.setAttribute('aria-expanded', 'false');
    }
  }

  function toggleEqMenu() {
    const menu = $('#eq-menu');
    if (!menu) return;
    if (menu.hidden) openEqMenu();
    else closeEqMenu();
  }

  function chooseEqPreset(preset) {
    closeEqMenu();
    setEqPreset(preset);
  }

  // ---------- 单曲播放界面：唱片 + 歌词 + 评论 ----------

  let npKey = null;
  let npDiscKey = '';

  function openNowPlaying() {
    const cur = S.current;
    if (!cur || !cur.track) { toast('还没有开始播放歌曲'); return; }
    const np = $('#np');
    if (!np) return;
    np.hidden = false;
    S.np.open = true;
    npDiscKey = '';
    updateNowPlaying();
    setNapTab(S.np.tab || 'lyric');
  }

  function closeNowPlaying() {
    const np = $('#np');
    if (np) np.hidden = true;
    S.np.open = false;
  }

  function updateNowPlaying() {
    const np = $('#np');
    if (!np || np.hidden) return;
    const cur = S.current, tr = cur && cur.track;
    const isRadio = !!(cur && cur.kind === 'radio');
    const cover = !isRadio && tr && tr.cover ? String(tr.cover) : '';
    const disc = $('#np-disc');
    if (disc) {
      const discKey = isRadio ? `radio|${cur.stationId}` : (tr ? tr.key + '|' + cover : '');
      if (npDiscKey !== discKey) {
        npDiscKey = discKey;
        const ph = isRadio
          ? `<div class="cover-ph radio-ph">${esc(radioGlyph(cur.station || tr))}</div>`
          : `<div class="cover-ph">♪</div>${cover ? `<img src="${esc(cover)}" referrerpolicy="no-referrer" onerror="this.remove()">` : ''}`;
        disc.innerHTML = `<div class="np-sheen"></div><div class="np-label">${ph}</div>`;
      }
      disc.classList.toggle('playing', !!S.playing && !!cur && (!!cur.hash || isRadio) && !S.prep.active);
    }
    $('#np-title').textContent = tr ? tr.name : T('未在播放');
    $('#np-artist').textContent = tr ? [tr.artist, tr.album].filter(Boolean).join(' · ') : '';
    const badge = $('#np-origin');
    if (cur && cur.origin) {
      badge.hidden = false;
      badge.className = 'badge origin ' + cur.origin;
      badge.textContent = originLabel(cur);
    } else {
      badge.hidden = true;
    }
    const bg = $('#np-bg');
    if (bg) {
      try { bg.style.backgroundImage = cover ? `url("${cover.replace(/["\\]/g, '\\$&')}")` : ''; } catch (_) { bg.style.backgroundImage = ''; }
    }
    const tabs = np.querySelector('.np-tabs');
    if (tabs) tabs.hidden = isRadio;
    const key = tr ? tr.key : null;
    if (isRadio) {
      if (npKey !== key) {
        npKey = key;
        resetNapState(key);
      }
      renderNapLyric();
      return;
    }
    if (npKey !== key) {
      npKey = key;
      resetNapState(key);
      if (key) {
        loadLyric(key);
        if (S.np.tab === 'comments') loadComments(key);
      }
    }
  }

  function resetNapState(key) {
    S.lyric = { key, loading: false, error: '', lines: [], idx: -1, lockedUntil: 0 };
    S.comment = { key, loading: false, error: '', data: null };
    renderNapLyric();
    renderNapComments();
    updateBarLyric();
  }

  function setNapTab(tab) {
    const cur = S.current;
    if (cur && cur.kind === 'radio') tab = 'lyric';
    if (tab !== 'comments' && tab !== 'eq') tab = 'lyric';
    S.np.tab = tab;
    document.querySelectorAll('.np-tab').forEach((b) => b.classList.toggle('on', b.dataset.tab === tab));
    const lp = $('#np-lyric-pane'), cp = $('#np-comments-pane'), ep = $('#np-eq-pane');
    if (lp) lp.hidden = tab !== 'lyric';
    if (cp) cp.hidden = tab !== 'comments';
    if (ep) ep.hidden = tab !== 'eq';
    if (tab === 'comments') {
      renderNapComments();
      if (cur && cur.kind !== 'radio' && cur.track) loadComments(cur.track.key);
    } else if (tab === 'eq') {
      renderNapEq();
    } else {
      renderNapLyric();
      syncLyric(true);
    }
  }

  // ----- 歌词 -----

  // 解析 LRC 风格歌词：兼容标准逐行 LRC、多时间标签行、以及 QQ/酷狗/网易的逐字内嵌时间标签
  function parseLrc(text) {
    const out = [];
    const raw = String(text || '').replace(/\r\n?/g, '\n');
    const tagRe = /\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]/g;
    const innerRe = /\[\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?\]/g;
    for (const rawLine of raw.split('\n')) {
      const line = rawLine.trim();
      if (!line || line[0] !== '[') continue;
      tagRe.lastIndex = 0;
      const times = [];
      let m, lastEnd = 0;
      while ((m = tagRe.exec(line)) && m.index === lastEnd) {
        const mm = parseInt(m[1], 10), ss = parseInt(m[2], 10);
        const frac = m[3] || '';
        let ms = 0;
        if (frac.length === 3) ms = parseInt(frac, 10);
        else if (frac.length === 2) ms = parseInt(frac, 10) * 10;
        else if (frac.length === 1) ms = parseInt(frac, 10) * 100;
        if (ss < 60) times.push(mm * 60 + ss + ms / 1000);
        lastEnd = tagRe.lastIndex;
      }
      if (!times.length) continue;
      const body = line.slice(lastEnd).replace(innerRe, '').replace(/\s+/g, ' ').trim();
      if (!body) continue;
      for (const t of times) out.push({ t, text: body });
    }
    out.sort((a, b) => a.t - b.t);
    // 合并同一时间点的重复行
    const merged = [];
    for (const l of out) {
      const prev = merged[merged.length - 1];
      if (prev && Math.abs(prev.t - l.t) < 0.006 && prev.text === l.text) continue;
      merged.push(l);
    }
    // 过滤制作人员信息行（作词/作曲/编曲/制作人等）
    const creditRe = /^(作词|作曲|编曲|词|曲|词曲|制作人|制作|监制|出品人?|发行|录音师?|录音室|混音师?|母带(?:工程师)?|和声|合声|吉他|贝斯|鼓|弦乐|键盘|策划|统筹|企划|宣传|OP|SP|ISRC|Lyricist|Composer|Arranger|Producer|Mix(?:ed)?|Master(?:ed)?)\s*[:：/]/i;
    const filtered = merged.filter((l) => !creditRe.test(l.text));
    return filtered.length ? filtered : merged;
  }

  function lyricIndexAt(lines, t) {
    let lo = 0, hi = lines.length - 1, ans = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (lines[mid].t <= t + 0.15) { ans = mid; lo = mid + 1; } else hi = mid - 1;
    }
    return ans;
  }

  async function loadLyric(key, force) {
    if (!key) return;
    if (S.current && S.current.kind === 'radio') return;
    if (!force) {
      if (S.lyric.key === key && (S.lyric.loading || S.lyric.lines.length || S.lyric.error)) return;
      const cached = lyricCache.get(key);
      if (cached) {
        S.lyric = { key, loading: false, error: cached.error || '', lines: cached.lines || [], idx: -1, lockedUntil: 0 };
        renderNapLyric();
        syncLyric(true);
        updateBarLyric();
        return;
      }
    }
    S.lyric = { key, loading: true, error: '', lines: [], idx: -1, lockedUntil: 0 };
    renderNapLyric();
    updateBarLyric();
    try {
      const d = await api('GET', '/api/lyric?key=' + encodeURIComponent(key));
      const lines = parseLrc(d && d.lyric);
      if (!lines.length) throw new Error(T('暂未找到这首歌的歌词'));
      lyricCache.set(key, { lines });
      if (S.lyric.key !== key) return;
      S.lyric = { key, loading: false, error: '', lines, idx: -1, lockedUntil: 0 };
      renderNapLyric();
      syncLyric(true);
      updateBarLyric();
    } catch (e) {
      const msg = (e && e.message) || T('暂未找到这首歌的歌词');
      lyricCache.set(key, { lines: [], error: msg });
      if (S.lyric.key !== key) return;
      S.lyric = { key, loading: false, error: msg, lines: [], idx: -1, lockedUntil: 0 };
      renderNapLyric();
      updateBarLyric();
    }
  }

  function renderNapLyric() {
    const box = $('#np-lyric');
    if (!box) return;
    const cur = S.current, curKey = cur && cur.track ? cur.track.key : null;
    const ly = S.lyric;
    const isEmpty = (html) => { box.classList.add('is-empty'); box.innerHTML = `<div class="np-empty">${html}</div>`; };
    if (!curKey) { isEmpty(T('选择一首歌开始播放')); return; }
    if (cur && cur.kind === 'radio') {
      const st = cur.station || {};
      const tr = cur.track || {};
      isEmpty(`<div class="radio-np">
        <div class="radio-np-live"><span class="dot on"></span>${T('正在直播')}</div>
        <div class="radio-np-name">${esc(st.name || tr.name || '')}</div>
        <div class="radio-np-meta">${esc(radioMeta(st) || tr.artist || '')}</div>
        ${st.desc ? `<div class="radio-np-desc">${esc(st.desc)}</div>` : ''}
        <div class="radio-np-tip">${T('广播为实时直播，暂不支持歌词、评论与进度拖动')}</div>
      </div>`);
      return;
    }
    if (!ly || ly.key !== curKey) { box.classList.remove('is-empty'); box.innerHTML = ''; return; }
    if (ly.loading) { isEmpty(`<span class="np-loading">${ICON.spinner}<span>${T('歌词加载中…')}</span></span>`); return; }
    if (ly.error) { isEmpty(esc(ly.error)); return; }
    if (!ly.lines.length) { isEmpty(T('暂时没有歌词')); return; }
    box.classList.remove('is-empty');
    box.innerHTML = ly.lines.map((l, i) => `<div class="ly-line" data-i="${i}" data-t="${l.t}">${esc(l.text)}</div>`).join('');
    box.scrollTop = 0;
    ly.idx = -1;
  }

  function syncLyric(force) {
    if (!S.np.open || S.np.tab !== 'lyric') return;
    const ly = S.lyric, cur = S.current;
    if (!cur || !cur.track || !ly || ly.key !== cur.track.key || !ly.lines.length) return;
    const box = $('#np-lyric');
    if (!box) return;
    const t = cur.hash && !S.prep.active ? audio.currentTime : 0;
    const idx = lyricIndexAt(ly.lines, t);
    if (idx === ly.idx && !force) return;
    ly.idx = idx;
    const nodes = box.children;
    for (let i = 0; i < nodes.length; i++) {
      nodes[i].classList.toggle('cur', i === idx);
      nodes[i].classList.toggle('near', idx >= 0 && Math.abs(i - idx) === 1);
    }
    if (idx >= 0 && Date.now() >= (ly.lockedUntil || 0)) {
      const el = nodes[idx];
      if (el) box.scrollTo({ top: Math.max(0, el.offsetTop - box.clientHeight / 2 + el.offsetHeight / 2), behavior: force ? 'auto' : 'smooth' });
    }
  }

  // ----- 评论 -----

  function fmtCount(n) {
    n = Number(n) || 0;
    if (S.lang !== 'zh-CN') {
      try {
        return new Intl.NumberFormat(langTag(), { notation: 'compact', maximumFractionDigits: 1 }).format(n);
      } catch (_) { /* fall back below */ }
    }
    if (n >= 1e8) return (n / 1e8).toFixed(1).replace(/\.0$/, '') + T('亿');
    if (n >= 1e4) return (n / 1e4).toFixed(1).replace(/\.0$/, '') + T('万');
    return String(n);
  }

  function fmtCommentDate(sec) {
    sec = Number(sec) || 0;
    if (!sec) return '';
    if (sec > 1e11) sec = Math.floor(sec / 1000);
    const d = new Date(sec * 1000);
    if (isNaN(d.getTime())) return '';
    const now = new Date();
    try {
      const sameYear = d.getFullYear() === now.getFullYear();
      return new Intl.DateTimeFormat(langTag(), sameYear
        ? { month: 'short', day: 'numeric' }
        : { year: 'numeric', month: 'short', day: 'numeric' }).format(d);
    } catch (_) {
      return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;
    }
  }

  function commentItemHtml(c) {
    const av = c.avatar ? String(c.avatar).replace(/^http:\/\//, 'https://') : '';
    const initial = esc((c.user || '?').slice(0, 1));
    return `<div class="cm-item">
      <div class="cm-avatar"><span>${initial}</span>${av ? `<img src="${esc(av)}" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.remove()">` : ''}</div>
      <div class="cm-main">
        <div class="cm-top"><span class="cm-user">${esc(c.user)}</span>${c.hot ? `<span class="cm-hot">${T('热评')}</span>` : ''}${c.likes ? `<span class="cm-like">${esc(T('{n} 赞', { n: fmtCount(c.likes) }))}</span>` : ''}</div>
        <div class="cm-text">${c.replied_to ? `<span class="cm-reply">${T('回复 {user}：', { user: esc(c.replied_to) })}</span>` : ''}${esc(c.content)}</div>
        <div class="cm-time">${esc(fmtCommentDate(c.time))}</div>
      </div>
    </div>`;
  }

  async function loadComments(key, force) {
    if (!key) return;
    if (S.current && S.current.kind === 'radio') return;
    if (!force) {
      if (S.comment.key === key && (S.comment.loading || S.comment.data || S.comment.error)) return;
      if (commentCache.has(key)) {
        S.comment = { key, loading: false, error: '', data: commentCache.get(key) };
        renderNapComments();
        return;
      }
    }
    S.comment = { key, loading: true, error: '', data: null };
    renderNapComments();
    try {
      const d = await api('GET', '/api/comments?key=' + encodeURIComponent(key) + '&limit=30');
      commentCache.set(key, d);
      if (S.comment.key !== key) return;
      S.comment = { key, loading: false, error: '', data: d };
    } catch (e) {
      if (S.comment.key !== key) return;
      S.comment = { key, loading: false, error: (e && e.message) || T('评论加载失败'), data: null };
    }
    renderNapComments();
  }

  function renderNapComments() {
    const box = $('#np-comments');
    if (!box) return;
    const cur = S.current, curKey = cur && cur.track ? cur.track.key : null;
    const c = S.comment;
    const isEmpty = (html) => { box.classList.add('is-empty'); box.innerHTML = `<div class="np-empty">${html}</div>`; };
    if (!curKey) { isEmpty(T('选择一首歌开始播放')); return; }
    if (!c || c.key !== curKey) { box.classList.remove('is-empty'); box.innerHTML = ''; return; }
    if (c.loading) { isEmpty(`<span class="np-loading">${ICON.spinner}<span>${T('评论加载中…')}</span></span>`); return; }
    if (c.error) { isEmpty(esc(c.error)); return; }
    const d = c.data;
    const hot = (d && d.hot) || [], list = (d && d.comments) || [];
    if (!d || (!hot.length && !list.length)) { isEmpty(esc((d && d.note) || T('暂无评论'))); return; }
    box.classList.remove('is-empty');
    let html = `<div class="cm-head"><span>${d.total ? T('共 {n} 条评论', { n: esc(fmtCount(d.total)) }) : T('评论')}</span><button class="cm-refresh" id="cm-refresh" title="${T('刷新评论')}">↻</button></div>`;
    if (hot.length) html += `<div class="cm-sec">${T('热门评论')}</div>` + hot.map((x) => commentItemHtml(x)).join('');
    if (list.length) html += `<div class="cm-sec">${T('最新评论')}</div>` + list.map((x) => commentItemHtml({ ...x, hot: false })).join('');
    box.innerHTML = html;
    box.scrollTop = 0;
  }

  // ---------- 业务动作 ----------

  async function doSearch(page = 1) {
    const s = S.search;
    if (typeof page !== 'number' || page < 1) page = 1;
    s.q = ($('#q') ? $('#q').value : s.q).trim();
    if (!s.q) { toast('请输入搜索关键词'); return; }
    const req = { q: s.q, type: s.type, page };
    s.loading = true;
    s.error = '';
    s.searched = true;
    s.page = page;
    scrollMainTop();
    renderView();
    try {
      const qs = new URLSearchParams({ q: req.q, type: req.type, page: String(page), page_size: String(s.pageSize) });
      const r = await api('GET', '/api/search?' + qs.toString());
      if (s.q !== req.q || s.type !== req.type || s.page !== page) return; // 已发起更新的搜索
      if (req.type === 'tracks') s.tracks = r.tracks || [];
      else s.playlists = r.playlists || [];
      s.hasMore = !!r.has_more;
    } catch (e) {
      if (s.q !== req.q || s.type !== req.type || s.page !== page) return;
      s.error = e.message;
      if (req.type === 'tracks') s.tracks = []; else s.playlists = [];
      s.hasMore = false;
    }
    s.loading = false;
    renderView();
    if (req.type === 'tracks') loadHeat(false);
  }

  function ctxTracks(ctx) {
    switch (ctx) {
      case 'playlist': return S.playlistView ? S.playlistView.tracks : [];
      case 'list': return S.listView ? S.listView.tracks : [];
      case 'shared': return S.sharedDetail ? S.sharedDetail.tracks : [];
      case 'fav': return S.favorites.tracks;
      case 'history': return S.history.map((h) => h.track);
      default: return S.search.tracks;
    }
  }

  function playFromContext(ctx, key) {
    const list = ctxTracks(ctx);
    const track = list.find((t) => t.key === key);
    if (track) playTrack(track, list);
  }

  function patchTrackCached(key, cached) {
    const lists = [S.search.tracks, S.favorites.tracks, S.queue];
    if (S.playlistView) lists.push(S.playlistView.tracks);
    if (S.listView) lists.push(S.listView.tracks);
    if (S.sharedDetail) lists.push(S.sharedDetail.tracks);
    for (const list of lists) for (const t of list) if (t && t.key === key) t.cached = cached;
    for (const h of S.history) if (h.track.key === key) h.track.cached = cached;
    if (S.current && S.current.track && S.current.track.key === key) S.current.track.cached = cached;
  }

  function patchTrackFavorite(key, fav) {
    const lists = [S.search.tracks, S.favorites.tracks, S.queue];
    if (S.playlistView) lists.push(S.playlistView.tracks);
    if (S.listView) lists.push(S.listView.tracks);
    if (S.sharedDetail) lists.push(S.sharedDetail.tracks);
    for (const list of lists) for (const t of list) if (t && t.key === key) t.favorite = fav;
    for (const h of S.history) if (h.track.key === key) h.track.favorite = fav;
    if (S.current && S.current.track && S.current.track.key === key) S.current.track.favorite = fav;
  }

  function patchPlaylistFavorite(key, fav) {
    for (const list of [S.search.playlists, S.favorites.playlists]) for (const p of list) if (p && p.key === key) p.favorite = fav;
    if (S.playlistView && S.playlistView.playlist && S.playlistView.playlist.key === key) S.playlistView.playlist.favorite = fav;
  }

  function updateMiniFavUi() {
    const btn = $('#p-mini-fav');
    if (!btn) return;
    const tr = S.current && S.current.track;
    const on = !!(tr && tr.favorite);
    btn.classList.toggle('on', on);
    btn.disabled = !tr || !tr.key;
    btn.title = on ? T('取消收藏当前歌曲') : T('收藏当前歌曲');
    btn.setAttribute('aria-pressed', on ? 'true' : 'false');
  }

  function toggleMiniFavorite() {
    const tr = S.current && S.current.track;
    if (!tr || !tr.key) { toast(T('当前没有播放歌曲')); return; }
    toggleFavTrack(tr.key);
  }

  function toggleMiniPinned() {
    S.miniPinned = !S.miniPinned;
    try { localStorage.setItem('musicnet.miniPinned', S.miniPinned ? '1' : '0'); } catch (_) { /* ignore */ }
    applyMiniPin();
    toast(S.miniPinned ? T('迷你窗口已置顶') : T('迷你窗口已取消置顶'));
  }

  async function toggleFavTrack(key) {
    try {
      const r = await api('POST', '/api/favorite', { type: 'track', key });
      patchTrackFavorite(key, r.favorite);
      updateMiniFavUi();
      if (!r.favorite) {
        S.favorites.tracks = S.favorites.tracks.filter((t) => t.key !== key);
        if (S.queue && S.current && S.current.track && S.current.track.key === key) {
          S.queue = S.queue.filter((t) => t.key !== key);
          if (S.queueIndex >= S.queue.length) S.queueIndex = S.queue.length - 1;
        }
      }
      renderView();
      // 收藏后在歌单页要看到新歌：下次进入歌单页会拉取；此处若已在该页则静默刷新
      if (S.view === 'lists') refreshFavoritesQuiet();
    } catch (e) { toast(e.message); }
  }

  async function toggleFavPlaylist(key) {
    try {
      const r = await api('POST', '/api/favorite', { type: 'playlist', key });
      patchPlaylistFavorite(key, r.favorite);
      if (!r.favorite) {
        S.favorites.playlists = S.favorites.playlists.filter((p) => p.key !== key);
      } else if (S.view === 'lists') {
        refreshFavoritesQuiet();
      }
      renderView();
    } catch (e) { toast(e.message); }
  }

  async function openPlaylist(key, refresh) {
    const prev = S.playlistView && S.playlistView.playlist && S.playlistView.playlist.key === key ? S.playlistView.playlist : null;
    if (S.view !== 'playlist') S.playlistFrom = S.view;
    S.view = 'playlist';
    S.playlistView = { key, playlist: prev, tracks: prev ? (S.playlistView.tracks || []) : [], loading: true, error: '' };
    renderView();
    scrollMainTop();
    try {
      const r = await api('GET', `/api/playlist?key=${encodeURIComponent(key)}${refresh ? '&refresh=1' : ''}`);
      S.playlistView = { key, playlist: r.playlist, tracks: r.tracks || [], loading: false, error: '' };
    } catch (e) {
      if (S.playlistView && S.playlistView.key === key) {
        S.playlistView.loading = false;
        S.playlistView.error = e.message;
      }
    }
    if (S.view === 'playlist') renderView();
    loadOffline();
    loadWhitelist();
  }

  // 点击曲目行的专辑名：按「专辑名 + 歌手」查找专辑并打开专辑页。
  async function openAlbum(name, artist) {
    name = (name || '').trim();
    if (!name) return;
    const placeholder = { key: '', name, creator: artist || '', kind: 'album', cover: '', track_count: 0, description: '' };
    if (S.view !== 'playlist') S.playlistFrom = S.view;
    S.view = 'playlist';
    S.playlistView = { key: '', playlist: placeholder, tracks: [], loading: true, error: '' };
    renderView();
    scrollMainTop();
    try {
      const qs = new URLSearchParams({ name, artist: artist || '' });
      const r = await api('GET', '/api/album?' + qs.toString());
      await openPlaylist(r.album.key);
    } catch (e) {
      if (S.view !== 'playlist') return;
      S.playlistView = { key: '', playlist: placeholder, tracks: [], loading: false, error: e.message || T('没有找到专辑「{name}」', { name }) };
      renderView();
    }
  }

  // ---------- 共享歌单 ----------

  function applySharedPage(s) {
    const all = s.allItems || [];
    const start = Math.max(0, (s.page - 1) * s.pageSize);
    s.items = all.slice(start, start + s.pageSize);
    s.total = all.length;
    s.hasMore = start + s.pageSize < all.length;
  }

  function setSharedPage(page) {
    const s = S.shared;
    const total = (s.allItems || []).length;
    const maxPage = Math.max(1, Math.ceil(total / s.pageSize));
    if (typeof page !== 'number' || page < 1 || page > maxPage || page === s.page) return;
    s.page = page;
    applySharedPage(s);
    if (S.view === 'shared') renderView();
    scrollMainTop();
  }

  function rerenderShared() {
    if (S.view !== 'shared' || S.shared.tab === 'heat' || S.shared.tab === 'now') return;
    const scrollEl = mainScrollEl();
    const top = scrollEl ? scrollEl.scrollTop : 0;
    const inp = $('#shared-q');
    const keep = inp && document.activeElement === inp
      ? { value: inp.value, start: inp.selectionStart, end: inp.selectionEnd }
      : null;
    renderView();
    if (keep) {
      const el = $('#shared-q');
      if (el) {
        el.value = keep.value;
        el.focus();
        try { el.setSelectionRange(keep.start, keep.end); } catch (_) { /* ignore */ }
      }
    }
    const afterScroll = mainScrollEl();
    if (afterScroll) afterScroll.scrollTop = top;
  }

  function flushSharedBody() {
    const s = S.shared;
    s.syncQueued = false;
    if (S.view !== 'shared' || s.tab === 'heat' || s.tab === 'now') return;
    const body = document.querySelector('#view .view-body');
    if (!body) { renderView(); return; }
    body.innerHTML = sharedBodyHtml();
  }

  function scheduleSharedSync(immediate = false) {
    const s = S.shared;
    if (immediate) {
      flushSharedBody();
      return;
    }
    if (s.syncQueued) return;
    s.syncQueued = true;
    const flush = () => {
      if (!s.syncQueued) return;
      flushSharedBody();
    };
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(flush);
    else setTimeout(flush, 16);
  }

  function sharedItemKey(p) {
    return `${(p && p.owner_id) || ''}\u0000${(p && p.id) || ''}`;
  }

  function sharedPeers() {
    return ((S.p2p && S.p2p.peers) || []).filter((p) => p && p.online);
  }

  function sharedPeerSig() {
    return sharedPeers().map((p) => p.id).filter(Boolean).sort().join(',');
  }

  function sharedMatchesLocal(p, q, node) {
    if (!p) return false;
    if (node && p.owner_id !== node) return false;
    const kw = String(q || '').trim().toLowerCase();
    if (!kw) return true;
    const hay = [p.name, p.owner_name, p.owner_id].concat(Array.isArray(p.preview) ? p.preview : []).join(' ').toLowerCase();
    return hay.includes(kw);
  }

  function cachedSharedPlaylists(q, node) {
    const c = S.sharedCache;
    const all = c && c.at ? (c.allItems || []) : [];
    if (!all.length) return [];
    return all.filter((p) => sharedMatchesLocal(p, q, node));
  }

  // 同 id 歌单以新数据覆盖，其它歌单去重追加；返回新增数量。
  function mergeSharedList(target, list, replaceExisting) {
    let added = 0;
    for (const raw of (Array.isArray(list) ? list : [])) {
      if (!raw || typeof raw !== 'object') continue;
      const key = sharedItemKey(raw);
      let idx = -1;
      for (let i = 0; i < target.length; i++) {
        if (sharedItemKey(target[i]) === key) { idx = i; break; }
      }
      if (idx >= 0) {
        if (replaceExisting) target[idx] = raw;
        continue;
      }
      target.push(raw);
      added++;
    }
    return added;
  }

  function appendSharedPlaylists(s, list) {
    const wasEmpty = !(s.allItems || []).length;
    const added = mergeSharedList(s.allItems, list, true);
    if (added || (Array.isArray(list) && list.length)) {
      applySharedPage(s);
      // 第一份歌单立即上屏，后续同批到达的歌单按帧合并刷新，既快又不抖动。
      scheduleSharedSync(wasEmpty);
    }
    return added;
  }

  function reconcileSharedItems(s) {
    const fresh = s.freshItems || [];
    const owners = new Set(s.freshOwners || []);
    if (!s.seeded) return; // 未使用缓存时，流式过程中已实时累积在 allItems 中
    const onlineIds = new Set(sharedPeers().map((p) => p.id));
    const merged = fresh.slice();
    const seen = new Set(merged.map(sharedItemKey));
    for (const old of (s.seedItems || [])) {
      const owner = old && old.owner_id;
      if (owners.has(owner)) continue; // 该节点本次成功响应，以最新结果为准（包括已清空歌单）
      if (onlineIds.size && !onlineIds.has(owner)) continue; // 节点已离线，不再展示旧缓存
      const key = sharedItemKey(old);
      if (seen.has(key)) continue;
      seen.add(key);
      merged.push(old);
    }
    if (merged.length || owners.size) {
      s.allItems = merged;
      s.seedItems = merged.slice();
    }
  }

  function updateSharedCache(items, online, nodes) {
    const c = S.sharedCache;
    c.at = Date.now();
    c.allItems = (Array.isArray(items) ? items : []).slice();
    c.online = Number(online) || 0;
    c.nodes = Number(nodes) || 0;
    c.p2p = true;
    c.peerSig = sharedPeerSig();
    c.error = '';
  }

  function handleSharedStreamEvent(s, ev) {
    if (!ev || typeof ev !== 'object') return;
    if (ev.type === 'start') {
      s.p2p = ev.p2p !== false;
      if (typeof ev.peers_online === 'number') s.online = ev.peers_online;
      s.nodes = 0;
      s.freshItems = [];
      s.freshOwners = [];
      s.streaming = true;
      s.loading = true;
      rerenderShared();
      return;
    }
    if (ev.type === 'playlist') {
      if (ev.playlist) {
        mergeSharedList(s.freshItems, [ev.playlist], true);
        appendSharedPlaylists(s, [ev.playlist]);
      }
      return;
    }
    if (ev.type === 'node') {
      s.nodes = (s.nodes || 0) + 1;
      if (ev.owner_id) s.freshOwners.push(ev.owner_id);
      if (Array.isArray(ev.playlists) && ev.playlists.length) {
        mergeSharedList(s.freshItems, ev.playlists, true);
        appendSharedPlaylists(s, ev.playlists);
      }
      return;
    }
    if (ev.type === 'done') {
      s.p2p = ev.p2p !== false;
      if (typeof ev.peers_online === 'number') s.online = ev.peers_online;
      if (typeof ev.nodes === 'number') s.nodes = ev.nodes;
      s.streaming = false;
      s.loading = false;
      reconcileSharedItems(s);
      const maxPage = Math.max(1, Math.ceil((s.allItems || []).length / s.pageSize));
      if (s.page > maxPage) s.page = maxPage;
      applySharedPage(s);
      if (s.p2p && !s.q && !s.node) updateSharedCache(s.allItems, s.online, s.nodes);
      rerenderShared();
    }
  }

  // 后台预热：发现其他在线节点时就把它们公开的共享歌单汇总进内存缓存。
  // 这样用户打开「共享歌单」页可直接看到内容，再由页面内的流式请求做最新一轮刷新。
  async function prefetchSharedPlaylists(force = false) {
    const c = S.sharedCache;
    if (!force && c.at && Date.now() - c.at < 30000) return;
    if (!sharedPeers().length) return;
    if (c.loading) return;
    if (S.view === 'shared' && S.shared.streaming) return;
    c.loading = true;
    const seq = ++c.seq;
    const ctrl = new AbortController();
    c.abort = ctrl;
    const fresh = [];
    const owners = new Set();
    let online = 0;
    let nodes = 0;
    try {
      const base = await desktopStreamBase();
      if (c.seq !== seq) return;
      const res = await fetch((base || '') + '/api/network/playlists/stream', {
        signal: ctrl.signal,
        headers: { Accept: 'application/x-ndjson' },
      });
      if (c.seq !== seq) return;
      if (!res.ok || !res.body || typeof res.body.getReader !== 'function') throw new Error('prefetch failed');
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = '';
      const handleLine = (line) => {
        const text = line.trim();
        if (!text || c.seq !== seq) return;
        let ev;
        try { ev = JSON.parse(text); } catch (_) { return; }
        if (!ev || typeof ev !== 'object') return;
        if (ev.type === 'start' || ev.type === 'done') {
          if (ev.p2p === false) return;
          if (typeof ev.peers_online === 'number') online = ev.peers_online;
          if (typeof ev.nodes === 'number') nodes = ev.nodes;
        } else if (ev.type === 'playlist') {
          if (ev.playlist) mergeSharedList(fresh, [ev.playlist], true);
        } else if (ev.type === 'node') {
          if (ev.owner_id) owners.add(ev.owner_id);
          if (Array.isArray(ev.playlists) && ev.playlists.length) mergeSharedList(fresh, ev.playlists, true);
        }
      };
      while (true) {
        const { value, done } = await reader.read();
        if (c.seq !== seq) { try { reader.cancel(); } catch (_) { /* ignore */ } return; }
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let nl;
        while ((nl = buf.indexOf('\n')) >= 0) {
          handleLine(buf.slice(0, nl));
          buf = buf.slice(nl + 1);
        }
      }
      buf += decoder.decode();
      handleLine(buf.trim());
      if (c.seq !== seq) return;
      // 成功响应的节点以本轮结果为准；仍在线但本轮取回失败的节点保留旧缓存，离线节点则淘汰。
      const onlineIds = new Set(sharedPeers().map((p) => p.id));
      const merged = fresh.slice();
      const seen = new Set(merged.map(sharedItemKey));
      for (const old of (c.allItems || [])) {
        const owner = old && old.owner_id;
        if (owners.has(owner)) continue;
        if (onlineIds.size && !onlineIds.has(owner)) continue;
        const key = sharedItemKey(old);
        if (seen.has(key)) continue;
        seen.add(key);
        merged.push(old);
      }
      updateSharedCache(merged, online, nodes);
    } catch (e) {
      if (e && e.name === 'AbortError') return;
      // 预热失败不打扰用户，保留上一次缓存，等下一轮再试
    } finally {
      if (c.seq === seq) {
        c.loading = false;
        c.abort = null;
      }
    }
  }

  function maybePrefetchShared() {
    const c = S.sharedCache;
    const sig = sharedPeerSig();
    if (!sig) return;
    if (S.view === 'shared' && S.shared.streaming) return;
    if (c.loading) return;
    const peerChanged = c.peerSig && c.peerSig !== sig;
    if (c.at && !peerChanged && Date.now() - c.at < 30000) return;
    prefetchSharedPlaylists(true);
  }

  async function loadShared(page = 1, refresh = false) {
    const s = S.shared;
    if (typeof page !== 'number' || page < 1) page = 1;
    const input = $('#shared-q');
    const q = (input ? input.value : s.q).trim();
    // 用户已进入共享歌单页，由页面内的流式请求接管；中止可能还在进行的后台预热，避免重复拉取。
    const cache = S.sharedCache;
    if (cache.loading) {
      cache.seq++;
      cache.loading = false;
      if (cache.abort) { try { cache.abort.abort(); } catch (_) { /* ignore */ } cache.abort = null; }
    }
    if (s.abort) { try { s.abort.abort(); } catch (_) { /* ignore */ } }
    const seq = (s.seq || 0) + 1;
    s.seq = seq;
    const ctrl = new AbortController();
    s.abort = ctrl;
    s.q = q;
    s.page = page;
    s.loading = true;
    s.streaming = true;
    s.error = '';
    // 若有后台提前汇总好的缓存，先用它直接上屏，再由下面的流式请求在后台刷新。
    const seed = (!refresh && cache.at) ? cachedSharedPlaylists(q, s.node) : [];
    s.seeded = seed.length > 0;
    s.seedItems = s.seeded ? seed.slice() : [];
    s.freshItems = [];
    s.freshOwners = [];
    if (s.seeded) {
      s.allItems = seed.slice();
      s.p2p = cache.p2p !== false;
      if (cache.online) s.online = cache.online;
      const maxPage = Math.max(1, Math.ceil(s.allItems.length / s.pageSize));
      if (s.page > maxPage) s.page = maxPage;
      applySharedPage(s);
    } else {
      s.allItems = [];
      s.items = [];
      s.total = 0;
      s.hasMore = false;
    }
    s.syncQueued = false;
    scrollMainTop();
    renderView();
    try {
      const qs = new URLSearchParams({ q });
      if (s.node) qs.set('node', s.node);
      if (refresh) qs.set('refresh', '1');
      const base = await desktopStreamBase();
      if (s.seq !== seq) return;
      const streamPath = '/api/network/playlists/stream?' + qs.toString();
      let res;
      try {
        res = await fetch(base ? base + streamPath : streamPath, {
          signal: ctrl.signal,
          headers: { Accept: 'application/x-ndjson' },
        });
      } catch (e) {
        if (e && e.name === 'AbortError') return;
        throw new Error(T('无法连接本地服务'));
      }
      if (s.seq !== seq) return;
      if (!res.ok) {
        let msg = T('请求失败（{status}）', { status: res.status });
        try {
          const j = await res.json();
          if (j && j.error) msg = j.error;
        } catch (_) { /* ignore */ }
        throw new Error(msg);
      }
      if (!res.body || typeof res.body.getReader !== 'function') {
        throw new Error(T('当前环境不支持流式加载'));
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = '';
      const handleLine = (line) => {
        const text = line.trim();
        if (!text || s.seq !== seq) return;
        let ev;
        try { ev = JSON.parse(text); } catch (_) { return; }
        handleSharedStreamEvent(s, ev);
      };
      while (true) {
        const { value, done } = await reader.read();
        if (s.seq !== seq) {
          try { reader.cancel(); } catch (_) { /* ignore */ }
          return;
        }
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let nl;
        while ((nl = buf.indexOf('\n')) >= 0) {
          handleLine(buf.slice(0, nl));
          buf = buf.slice(nl + 1);
        }
        if (s.seq !== seq) return;
      }
      buf += decoder.decode();
      let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        handleLine(buf.slice(0, nl));
        buf = buf.slice(nl + 1);
      }
      handleLine(buf);
      if (s.seq !== seq) return;
      s.streaming = false;
      s.loading = false;
      const maxPage = Math.max(1, Math.ceil((s.allItems || []).length / s.pageSize));
      if (s.page > maxPage) s.page = maxPage;
      applySharedPage(s);
      rerenderShared();
    } catch (e) {
      if (e && e.name === 'AbortError') return;
      if (s.seq !== seq) return;
      s.streaming = false;
      s.loading = false;
      if ((s.allItems || []).length) {
        toast(e.message || T('请求失败'));
        applySharedPage(s);
      } else {
        s.error = e.message || T('请求失败');
        s.items = [];
        s.total = 0;
        s.hasMore = false;
      }
      if (S.view === 'shared') rerenderShared();
    } finally {
      if (s.seq === seq) s.abort = null;
    }
  }

  async function openSharedDetail(node, id, force = false) {
    S.view = 'shared-detail';
    S.sharedDetail = { node, id, playlist: null, tracks: [], loading: true, error: '' };
    renderView();
    scrollMainTop();
    try {
      const qs = new URLSearchParams({ node, id });
      if (force) qs.set('refresh', '1');
      const r = await api('GET', '/api/network/playlist?' + qs.toString());
      const d = S.sharedDetail;
      if (!d || d.node !== node || d.id !== id) return;
      d.playlist = r.playlist || {};
      d.tracks = r.tracks || [];
      d.loading = false;
      d.error = '';
    } catch (e) {
      const d = S.sharedDetail;
      if (!d || d.node !== node || d.id !== id) return;
      d.loading = false;
      d.error = e.message;
    }
    if (S.view === 'shared-detail') renderView();
  }

  async function importSharedPlaylist(node, id) {
    toast('正在导入共享歌单…');
    try {
      const r = await api('POST', '/api/network/playlists/import', { node, id });
      toast(T('已导入为歌单「{name}」（{n} 首）', { name: r.list.name, n: r.list.track_count }));
      await refreshListsQuiet();
      openList(r.list.key);
    } catch (e) { toast(e.message); }
  }

  // ---------- 我的歌单 ----------

  async function loadLists() {
    S.lists.loading = true;
    if (S.view === 'lists') renderView();
    try {
      const r = await api('GET', '/api/lists');
      S.lists.items = r.lists || [];
    } catch (e) { toast(e.message); }
    S.lists.loading = false;
    if (S.view === 'lists') renderView();
  }

  async function refreshListsQuiet() {
    try {
      const r = await api('GET', '/api/lists');
      S.lists.items = r.lists || [];
    } catch (_) { /* ignore */ }
  }

  async function openList(key) {
    S.view = 'list';
    S.listView = { key, list: null, tracks: [], loading: true, error: '' };
    renderView();
    scrollMainTop();
    try {
      const r = await api('GET', '/api/list/' + encodeURIComponent(key));
      if (!S.listView || S.listView.key !== key) return;
      S.listView = { key, list: r.list, tracks: r.tracks || [], loading: false, error: '' };
    } catch (e) {
      if (S.listView && S.listView.key === key) {
        S.listView.loading = false;
        S.listView.error = e.message;
      }
    }
    if (S.view === 'list') renderView();
    loadOffline();
    loadWhitelist();
  }

  async function savePlaylistAsList(pk) {
    toast('正在保存到我的歌单…');
    try {
      const r = await api('POST', '/api/lists', { from_playlist: pk });
      toast(r.existing ? T('这个歌单已在「{name}」里', { name: r.list.name }) : T('已收藏为歌单「{name}」（{n} 首）', { name: r.list.name, n: r.list.track_count }));
      await refreshListsQuiet();
      openList(r.list.key);
    } catch (e) { toast(e.message); }
  }

  // ---------- 离线歌单 ----------

  function offlineInfo(key) {
    return (S.offline.playlists && S.offline.playlists[key]) || null;
  }

  function applyOfflineReport(r) {
    const next = {};
    for (const p of ((r && r.playlists) || [])) next[p.key] = p;
    S.offline.playlists = next;
    S.offline.task = (r && r.task) || null;
    S.offline.lastState = S.offline.task ? S.offline.task.state : '';
  }

  function renderOfflineIfVisible() {
    if (S.view !== 'lists' && S.view !== 'playlist' && S.view !== 'list') return;
    const ae = document.activeElement;
    if (ae && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA')) return;
    renderViewKeepScroll();
  }

  function scheduleOfflinePoll() {
    clearTimeout(S.offline.timer);
    const t = S.offline.task;
    if (!t) return;
    const active = t.state === 'running' || (t.state === 'paused' && t.current_key);
    if (!active) return;
    S.offline.timer = setTimeout(() => {
      if (document.hidden) { scheduleOfflinePoll(); return; }
      loadOffline();
    }, 1200);
  }

  async function refreshOfflineViews() {
    if (S.view === 'lists') { loadLists(); loadFavorites(); }
    else if (S.view === 'playlist' && S.playlistView && S.playlistView.key) openPlaylist(S.playlistView.key, false);
    else if (S.view === 'list' && S.listView && S.listView.key) openList(S.listView.key);
  }

  async function loadOffline() {
    if (S.offline.loading) return;
    S.offline.loading = true;
    const prevState = S.offline.task ? S.offline.task.state : '';
    try {
      const r = await api('GET', '/api/offline/status');
      applyOfflineReport(r);
    } catch (_) { /* 离线状态是增强信息，失败不阻塞歌单页 */ }
    S.offline.loading = false;
    const state = S.offline.task ? S.offline.task.state : '';
    if (prevState === 'running' && state !== 'running') refreshOfflineViews();
    renderOfflineIfVisible();
    scheduleOfflinePoll();
  }

  async function toggleOffline(key, kind) {
    if (!key) return;
    const offline = !offlineInfo(key);
    try {
      const r = await api('POST', '/api/offline/toggle', { key, kind: kind || 'playlist', offline });
      applyOfflineReport(r);
      toast(offline ? T('已加入离线歌单，后台开始准备歌曲') : T('已取消离线保存'));
      renderOfflineIfVisible();
      scheduleOfflinePoll();
    } catch (e) { toast(e.message); }
  }

  async function offlineControl(action) {
    try {
      const r = await api('POST', '/api/offline/control', { action });
      applyOfflineReport(r);
      if (action === 'pause') toast(T('已暂停离线下载（当前歌曲完成后停止）'));
      else if (action === 'resume') toast(T('继续离线下载'));
      else if (action === 'retry') toast(T('正在重试失败的歌曲'));
      renderOfflineIfVisible();
      scheduleOfflinePoll();
    } catch (e) { toast(e.message); }
  }

  function offlineTaskCardHtml() {
    const t = S.offline.task;
    if (!t || (!t.total && t.state === 'idle')) return '';
    const stateLabel = {
      running: T('正在后台离线下载'),
      paused: T('已暂停'),
      done: t.failed > 0 ? T('部分歌曲离线失败') : T('离线歌曲已全部就绪'),
      idle: T('暂无离线任务'),
    }[t.state] || t.state;
    const pct = t.total ? Math.max(0, Math.min(100, Math.round(t.cached * 100 / t.total))) : 0;
    let cur = '';
    if (t.current_key && t.state === 'running') {
      const p = phaseText({ phase: t.current_phase, progress: t.current_progress });
      cur = T('正在处理：{name}{artist} · {phase}', { name: t.current_name || t.current_key, artist: t.current_artist ? ' - ' + t.current_artist : '', phase: p });
    }
    const failed = t.failed > 0 ? T(' · {n} 首失败', { n: t.failed }) : '';
    let btns = '';
    if (t.state === 'running') btns += `<button class="btn sm" data-act="offline-pause">${T('暂停')}</button>`;
    if (t.state === 'paused') btns += `<button class="btn sm primary" data-act="offline-resume">${T('继续')}</button>`;
    if (t.failed > 0) btns += `<button class="btn sm" data-act="offline-retry">${T('重试失败歌曲')}</button>`;
    return `<div class="card offline-task-card">
      <div class="cache-task-line"><b>${T('离线歌单下载')}</b><span>${esc(stateLabel)}${esc(failed)}</span></div>
      <div class="cache-bar"><i style="width:${pct}%"></i></div>
      <div class="cache-task-line"><span>${T('已离线 {cached}/{total} 首', { cached: t.cached || 0, total: t.total || 0 })}</span><span class="offline-task-actions">${btns}</span></div>
      ${cur ? `<div class="hint">${esc(cur)}</div>` : ''}
      ${t.failed > 0 && t.last_error ? `<div class="hint">${esc(T('最近错误：{err}', { err: t.last_error }))}</div>` : ''}
    </div>`;
  }

  function offlineActionBtn(key, kind) {
    const oi = offlineInfo(key);
    const label = oi
      ? (oi.missing > 0 ? T('已离线 {cached}/{total} 首', { cached: oi.cached, total: oi.total }) : T('已离线'))
      : T('离线保存');
    const tip = oi ? T('已加入离线歌单，点击可取消离线保存') : T('把这{kind}的歌曲保存到本地，离线也能播放', { kind: kind === 'list' ? T('歌单') : T('歌单') });
    return `<button class="btn ${oi ? 'on' : ''}" data-act="toggle-offline" data-key="${esc(key)}" data-kind="${esc(kind)}" title="${esc(tip)}">${ICON.download ? ICON.download.replace('<svg', '<svg width="14" height="14"') : ''} ${esc(label)}</button>`;
  }

  function whitelistInfo(key) {
    return !!(S.whitelist.playlists && S.whitelist.playlists[key]);
  }

  function applyWhitelistReport(r) {
    const next = {};
    for (const p of ((r && r.playlists) || [])) next[p.key] = p;
    S.whitelist.playlists = next;
    S.whitelist.allowed_hashes = Number(r && r.allowed_hashes) || 0;
  }

  async function loadWhitelist() {
    if (S.whitelist.loading) return;
    S.whitelist.loading = true;
    try {
      const r = await api('GET', '/api/seed-whitelist');
      applyWhitelistReport(r);
    } catch (_) { /* 白名单是增强信息 */ }
    S.whitelist.loading = false;
    if (S.view === 'lists' || S.view === 'playlist' || S.view === 'list') {
      const ae = document.activeElement;
      if (!(ae && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA'))) renderViewKeepScroll();
    }
  }

  async function toggleSeedWhitelist(key, kind) {
    if (!key) return;
    const on = !whitelistInfo(key);
    try {
      const r = await api('POST', '/api/seed-whitelist/toggle', { key, kind: kind || 'playlist', on });
      applyWhitelistReport(r);
      toast(on ? T('已加入做种白名单') : T('已移出做种白名单'));
      if (S.view === 'playlist' || S.view === 'list') renderViewKeepScroll();
    } catch (e) { toast(e.message); }
  }

  function seedWhitelistBtn(key, kind) {
    const on = whitelistInfo(key);
    const tip = on ? T('该歌单已在做种白名单，点击移除（需开启「仅共享白名单歌单」）') : T('只允许该歌单的歌曲参与做种分享（需开启「仅共享白名单歌单」）');
    return `<button class="btn ${on ? 'on' : ''}" data-act="toggle-seed-whitelist" data-key="${esc(key)}" data-kind="${esc(kind)}" title="${esc(tip)}">${on ? T('已允许做种') : T('允许做种')}</button>`;
  }

  async function removeListItem(trackKey) {
    const lv = S.listView;
    if (!lv || !lv.list) return;
    try {
      await api('POST', `/api/list/${encodeURIComponent(lv.key)}/remove`, { key: trackKey });
      const removed = lv.tracks.find((t) => t.key === trackKey);
      lv.tracks = lv.tracks.filter((t) => t.key !== trackKey);
      if (lv.list) lv.list.track_count = lv.tracks.length;
      if (removed) refreshListsQuiet();
      renderView();
      toast(T('已移出歌单'));
    } catch (e) { toast(e.message); }
  }

  function stopCurrentPlayback() {
    pollToken++;
    audio.pause();
    audio.removeAttribute('src');
    audio.load();
    S.playing = false;
    S.failStreak = 0;
    S.current = null;
    S.prep = { active: false, phase: '', progress: 0, note: '', error: '' };
    updatePlayer();
  }

  // 移出当前歌单并删除这首歌的本地缓存文件。
  async function removeFromListAndDelete(trackKey) {
    const lv = S.listView;
    if (!lv || !lv.list) return;
    const listKey = lv.key;
    const wasCurrent = S.current && S.current.track && S.current.track.key === trackKey;
    if (wasCurrent) {
      // 先停止播放并释放音频文件句柄，避免 Windows 下删不掉正在读的分段文件。
      stopCurrentPlayback();
      S.queue = S.queue.filter((t) => t.key !== trackKey);
      if (S.queueIndex >= S.queue.length) S.queueIndex = S.queue.length - 1;
    }
    try {
      const r = await api('POST', '/api/cache/remove', { key: trackKey });
      await api('POST', `/api/list/${encodeURIComponent(listKey)}/remove`, { key: trackKey });
      closeModal();
      patchTrackCached(trackKey, false);
      lv.tracks = lv.tracks.filter((t) => t.key !== trackKey);
      if (lv.list) lv.list.track_count = lv.tracks.length;
      refreshListsQuiet();
      refreshStatus();
      if (S.view === 'list') renderView();
      toast(r.removed ? T('已移出歌单并删除本地文件（{size}）', { size: fmtBytes(r.freed) }) : T('已移出歌单（这首歌没有本地缓存文件）'));
    } catch (e) {
      closeModal();
      if (S.view === 'list') renderView();
      toast(e.message);
    }
  }

  async function addTrackToList(listKey, trackKey) {
    try {
      const r = await api('POST', `/api/list/${encodeURIComponent(listKey)}/items`, { key: trackKey });
      closeModal();
      toast(r.added ? T('已加入「{name}」', { name: r.list.name }) : T('「{name}」里已经有这首歌', { name: r.list.name }));
      refreshListsQuiet();
      if (S.view === 'list' && S.listView && S.listView.key === listKey) openList(listKey);
    } catch (e) { toast(e.message); }
  }

  async function createListAndAdd(name, trackKey) {
    try {
      const r = await api('POST', '/api/lists', { name, keys: [trackKey] });
      closeModal();
      toast(T('已新建「{name}」并加入歌曲', { name: r.list.name }));
      refreshListsQuiet();
    } catch (e) { toast(e.message); }
  }

  // ---------- 弹窗 ----------

  function openModal(m) {
    S.modal = m;
    renderModal();
  }

  function closeModal() {
    S.modal = null;
    renderModal();
  }

  function renderModal() {
    const root = $('#modal-root');
    if (!root) return;
    const m = S.modal;
    if (!m) {
      root.hidden = true;
      root.innerHTML = '';
      return;
    }
    root.hidden = false;
    let body = '';
    let foot = '';
    if (m.type === 'new-list') {
      body = `<div class="field"><label>${T('歌单名称')}</label><input id="modal-input" data-modal-input maxlength="60" placeholder="${T('例如：通勤循环')}" value="${esc(m.name || '')}" autocomplete="off"></div>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('取消')}</button><button class="btn primary" data-act="modal-confirm">${T('创建')}</button>`;
    } else if (m.type === 'import-playlist') {
      const platformOptions = [{ value: '', label: T('自动识别（粘贴分享链接时推荐）') }].concat(IMPORT_PLATFORMS.map((p) => ({ value: p.id, label: T(p.name) })));
      const platformDd = ddHtml({ name: 'modal-platform', options: platformOptions, value: m.platform || '', inputId: 'modal-platform', ariaLabel: T('音源平台') });
      body = `<div class="field"><label>${T('歌单分享链接或歌单 ID')}</label><input id="modal-input" data-modal-input maxlength="600" placeholder="${T('粘贴歌单分享链接，或输入纯歌单 ID')}" value="" autocomplete="off"></div>
        <div class="field"><label>${T('音源平台')}</label>${platformDd}</div>
        <div class="field"><label>${T('歌单名称（可选）')}</label><input id="modal-name-input" maxlength="60" placeholder="${T('不填则自动命名')}" value="" autocomplete="off"></div>
        <p class="modal-text">${T('支持网易云音乐、QQ音乐、酷狗、酷我、咪咕、JOOX、Audius。直接粘贴各平台的歌单分享链接会自动识别音源；如果只填纯歌单 ID，请手动选择音源平台。同一歌单重复导入会更新已有歌单。')}</p>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('取消')}</button><button class="btn primary" data-act="modal-confirm">${T('导入')}</button>`;
    } else if (m.type === 'add-to-list') {
      const items = S.lists.items || [];
      const listHtml = items.length
        ? `<div class="modal-list">${items.map((p) => `<button class="modal-item" data-act="modal-pick" data-key="${esc(p.key)}"><span class="mi-name">${esc(p.name)}</span><span class="mi-sub">${T('{n} 首', { n: p.track_count })}</span></button>`).join('')}</div>`
        : `<div class="modal-empty">${T('还没有歌单，在下面新建一个')}</div>`;
      body = `${listHtml}<div class="field"><label>${T('新建歌单并加入')}</label><div class="row"><input id="modal-input" data-modal-input maxlength="60" placeholder="${T('输入歌单名称')}" value="${esc(m.name || '')}" autocomplete="off"><button class="btn primary" data-act="modal-confirm">${T('新建并加入')}</button></div></div>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('关闭')}</button>`;
    } else if (m.type === 'rename-list') {
      body = `<div class="field"><label>${T('新名称')}</label><input id="modal-input" data-modal-input maxlength="60" value="${esc(m.name || '')}" autocomplete="off"></div>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('取消')}</button><button class="btn primary" data-act="modal-confirm">${T('保存')}</button>`;
    } else if (m.type === 'confirm-delete') {
      body = `<p class="modal-text">${T('确定删除歌单「{name}」吗？只是删掉这个歌单，歌曲本身和本地缓存不受影响。', { name: esc(m.name || '') })}</p>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('取消')}</button><button class="btn danger" data-act="modal-confirm">${T('删除')}</button>`;
    } else if (m.type === 'confirm-remove-delete') {
      body = m.cached
        ? `<p class="modal-text">${T('确定把「{name}」移出当前歌单，并删除它的本地缓存文件吗？删除后再次播放会重新从 P2P 节点或在线音源取回。', { name: esc(m.name || '') })}</p>`
        : `<p class="modal-text">${T('「{name}」目前没有本地缓存文件，将只把它移出当前歌单。', { name: esc(m.name || '') })}</p>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('取消')}</button>` + (m.cached
        ? `<button class="btn danger" data-act="modal-confirm">${T('移出并删除')}</button>`
        : `<button class="btn primary" data-act="modal-confirm">${T('移出歌单')}</button>`);
    } else if (m.type === 'install-pwa') {
      body = `<div class="pwa-install-body">
        <img class="pwa-install-logo" src="icon-128.png" alt="">
        <div>
          <p class="modal-text">${T('把 MusicNet 安装为桌面应用后，可从桌面或开始菜单以独立窗口启动，不需要额外安装运行时。')}</p>
          <p class="modal-text muted">${T('安装后仍由本机 MusicNet 程序提供本地服务：请从 MusicNet 快捷方式启动，它会自动唤起已安装的桌面应用。')}</p>
          <p class="modal-text muted">${T('首次打开独立窗口后，如果顶部仍显示系统标题栏，点击标题栏右上角的 ^ 即可隐藏标题栏，窗口按钮会直接合并到主界面右上角。')}</p>
        </div>
      </div>`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('暂不安装')}</button><button class="btn primary" data-act="modal-confirm">${T('立即安装')}</button>`;
    } else if (m.type === 'artist-links') {
      const links = m.links || [];
      const rows = links.map((l) => {
        const host = artistLinkHost(l.url);
        return `<button class="modal-item artist-link-item" data-act="modal-open-url" data-url="${esc(l.url)}" title="${esc(l.url)}"><span class="mi-name">${esc(artistLinkLabel(l))}</span><span class="mi-sub">${esc(host || '')}</span></button>`;
      }).join('');
      let content = '';
      if (m.loading) {
        content = `<div class="modal-empty">${T('正在查找歌手主页…')}</div>`;
      } else if (m.error) {
        content = `<div class="modal-empty err">${esc(m.error)}</div>`;
      } else if (rows) {
        content = `<div class="modal-list">${rows}</div>`;
      } else {
        content = `<div class="modal-empty">${T('暂未找到这位歌手的公开主页')}</div>`;
      }
      const avatar = m.avatar ? `<img class="artist-home-avatar" src="${esc(m.avatar)}" alt="" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.remove()">` : '';
      body = `<div class="artist-home-head">${avatar}<div class="artist-home-meta"><div class="artist-home-name">${esc(m.artist || m.name || '')}</div><div class="artist-home-tip">${T('会在系统浏览器中打开。手动绑定的主页保存在本机。')}</div></div></div>
        ${content}
        ${m.loading ? '' : `<div class="field artist-bind-field"><label>${T('绑定歌手主页（博客 / 微博 / B站 / 官网等）')}</label><div class="row"><input id="artist-bind-input" maxlength="600" placeholder="https://..." value="${esc(m.bindUrl || '')}" autocomplete="off"><button class="btn primary" data-act="artist-bind-confirm">${T('绑定')}</button></div></div>`}`;
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('关闭')}</button>`;
    } else if (m.type === 'artist-activity') {
      const news = m.news || [];
      const releases = m.releases || [];
      const updated = m.updated_at ? T(' · 更新于 {time}', { time: fmtWhen(m.updated_at * 1000) }) : '';
      const avatar = m.avatar ? `<img class="artist-home-avatar" src="${esc(m.avatar)}" alt="" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.remove()">` : '';
      let content = '';
      if (m.loading) {
        content = `<div class="modal-empty">${T('正在汇总近期资讯与作品…')}</div>`;
      } else if (m.error) {
        content = `<div class="modal-empty err">${esc(m.error)}</div>`;
      } else {
        const moreUrl = 'https://news.so.com/ns?q=' + encodeURIComponent(m.artist || m.name || '') + '&rank=pdate';
        const newsRows = news.map((n) => {
          const meta = [n.source, n.time].filter(Boolean).map((x) => esc(x)).join(' · ');
          return `<button class="artist-news-item" data-act="modal-open-url" data-url="${esc(n.url)}" title="${esc(n.url)}">
            <div class="artist-news-title">${feedKindBadge(n)}${esc(n.title)}</div>
            ${meta ? `<div class="artist-news-meta">${meta}</div>` : ''}
            ${n.summary ? `<div class="artist-news-summary">${esc(n.summary)}</div>` : ''}
          </button>`;
        }).join('');
        const newsHtml = newsRows
          ? `<div class="artist-news-list">${newsRows}</div>`
          : `<div class="modal-empty">${T('暂未找到近期相关资讯')}</div>`;
        const releaseRows = releases.map((r) => {
          const meta = [r.date, r.tracks ? T('{n} 首', { n: r.tracks }) : ''].filter(Boolean).join(' · ');
          const cover = r.cover
            ? `<span class="artist-release-cover"><img src="${esc(r.cover)}" alt="" referrerpolicy="no-referrer" loading="lazy" decoding="async" onerror="this.remove()"></span>`
            : `<span class="artist-release-cover ph">♪</span>`;
          return `<button class="artist-release-item" data-act="modal-open-url" data-url="${esc(r.url)}" title="${esc(r.url)}">
            ${cover}<span class="artist-release-meta"><span class="artist-release-title">${esc(r.title)}</span><span class="artist-release-sub">${esc(meta)}</span></span>
          </button>`;
        }).join('');
        const releaseHtml = releaseRows
          ? `<div class="artist-release-list">${releaseRows}</div>`
          : `<div class="modal-empty">${T('暂未找到近期作品')}</div>`;
        content = `
          ${m.partial ? `<div class="artist-act-warn">${T('部分来源暂时不可用，内容可能不完整，稍后可点击刷新重试。')}</div>` : ''}
          <div class="artist-act-sec">
            <div class="artist-act-sec-head"><span>${T('近期资讯')}</span><button class="artist-act-more" data-act="modal-open-url" data-url="${esc(moreUrl)}">${T('查看全部')} ↗</button></div>
            ${newsHtml}
          </div>
          <div class="artist-act-sec">
            <div class="artist-act-sec-head"><span>${T('近期作品')}</span><span class="artist-act-hint">${T('来自网易云音乐')}</span></div>
            ${releaseHtml}
          </div>`;
      }
      body = `<div class="artist-home-head">${avatar}<div class="artist-home-meta"><div class="artist-home-name">${esc(m.artist || m.name || '')}</div><div class="artist-home-tip">${T('收录近期全网资讯与新作品，点击条目在系统浏览器中查看原文。')}${updated}</div></div></div>${content}`;
      foot = `<button class="btn ghost" data-act="artist-activity-refresh"${m.loading || m.refreshing ? ' disabled' : ''}>${m.refreshing ? T('刷新中…') : T('刷新')}</button><button class="btn ghost" data-act="modal-cancel">${T('关闭')}</button>`;
    } else if (m.type === 'device-sync-qr') {
      const key = (S.settings && S.settings.device_sync_key) || '';
      body = `<div class="sync-qr-wrap">
        <img class="sync-qr-img" src="/api/device-sync/qr?k=${encodeURIComponent(key.slice(-8))}" alt="${T('设备同步二维码')}">
        <p class="modal-text">${T('用另一台 MusicNet 设备同步页的「扫码」扫描此二维码，即可自动导入同步码。')}</p>
        <div class="sync-qr-key kv-mono">${esc(key)}</div>
      </div>`;
      foot = `<button class="btn" data-act="sync-copy-key">${T('复制')}</button><button class="btn ghost" data-act="modal-cancel">${T('关闭')}</button>`;
    } else if (m.type === 'help' || m.type === 'changelog') {
      const doc = m.type === 'help' ? S.about.help : S.about.changelog;
      const loading = m.type === 'help' ? S.about.helpLoading : S.about.changelogLoading;
      const err = m.type === 'help' ? S.about.helpError : S.about.changelogError;
      if (loading && !doc) {
        body = `<div class="modal-empty">${T(m.type === 'help' ? '正在加载帮助文件…' : '正在加载更新日志…')}</div>`;
      } else if (err && !doc) {
        body = `<div class="empty err">${esc(m.type === 'help' ? T('帮助文件加载失败：{err}', { err }) : T('更新日志加载失败：{err}', { err }))}</div>`;
      } else {
        body = `<div class="help-doc">${mdToHtml(doc ? doc.markdown : '')}</div>`;
      }
      foot = `<button class="btn ghost" data-act="modal-cancel">${T('关闭')}</button>`;
    }
    root.innerHTML = `<div class="modal-mask" data-act="modal-cancel"></div>
      <div class="modal${(m.type === 'help' || m.type === 'changelog') ? ' modal-wide' : ''}${m.type === 'artist-activity' ? ' modal-artist-activity' : ''}" role="dialog">
        <div class="modal-head"><div class="modal-title">${esc(T(m.title || ''))}</div><button class="icon-btn" data-act="modal-cancel" title="${T('关闭')}">${ICON.close}</button></div>
        <div class="modal-body">${body}</div>
        <div class="modal-foot">${foot}</div>
      </div>`;
    const inp = root.querySelector('#modal-input');
    if (inp) { inp.focus(); inp.select(); }
  }

  async function modalConfirm() {
    const m = S.modal;
    if (!m) return;
    const input = document.querySelector('#modal-root #modal-input');
    const val = (input ? input.value : (m.name || '')).trim();
    if (m.type === 'new-list') {
      if (!val) { toast('请输入歌单名称'); return; }
      try {
        const r = await api('POST', '/api/lists', { name: val });
        closeModal();
        toast(T('已创建歌单「{name}」', { name: r.list.name }));
        await refreshListsQuiet();
        openList(r.list.key);
      } catch (e) { toast(e.message); }
    } else if (m.type === 'import-playlist') {
      const nameEl = document.querySelector('#modal-root #modal-name-input');
      const platformEl = document.querySelector('#modal-root #modal-platform');
      const link = val;
      const listName = (nameEl ? nameEl.value : '').trim();
      const platform = platformEl ? platformEl.value : '';
      if (!link) { toast('请粘贴歌单分享链接或输入歌单 ID'); return; }
      try {
        toast('正在识别并导入歌单…');
        const r = await api('POST', '/api/import/playlist', { platform, input: link, name: listName });
        closeModal();
        const fromName = r.platform_name || '在线音源';
        toast(r.updated
          ? T('已从{source}更新歌单「{name}」，共 {n} 首', { source: fromName, name: r.list.name, n: r.list.track_count })
          : T('已从{source}导入歌单「{name}」，共 {n} 首', { source: fromName, name: r.list.name, n: r.list.track_count }));
        await loadLists();
        openList(r.list.key);
      } catch (e) { toast(e.message); }
    } else if (m.type === 'add-to-list') {
      if (!val) { toast('请输入歌单名称'); return; }
      await createListAndAdd(val, m.trackKey);
    } else if (m.type === 'rename-list') {
      if (!val) { toast('请输入歌单名称'); return; }
      try {
        await api('PATCH', '/api/list/' + encodeURIComponent(m.key), { name: val });
        closeModal();
        toast('已重命名');
        await refreshListsQuiet();
        if (S.view === 'list' && S.listView && S.listView.key === m.key) openList(m.key);
      } catch (e) { toast(e.message); }
    } else if (m.type === 'confirm-delete') {
      try {
        await api('DELETE', '/api/list/' + encodeURIComponent(m.key));
        closeModal();
        toast(T('已删除歌单「{name}」', { name: m.name || '' }));
        S.listView = null;
        S.view = 'lists';
        renderView();
        await loadLists();
      } catch (e) { toast(e.message); }
    } else if (m.type === 'confirm-remove-delete') {
      await removeFromListAndDelete(m.key);
    } else if (m.type === 'install-pwa') {
      await triggerPwaInstall();
    }
  }

  async function openAddToListModal(trackKey) {
    await refreshListsQuiet();
    openModal({ type: 'add-to-list', title: '添加到歌单', trackKey });
  }

  function bindModalEvents() {
    const root = $('#modal-root');
    if (!root) return;
    root.addEventListener('click', (e) => {
      const el = e.target.closest('[data-act]');
      if (!el) return;
      const act = el.dataset.act;
      const m = S.modal;
      if (act === 'modal-cancel') {
        if (m && m.type === 'install-pwa') markPwaPromptDismissed();
        closeModal();
      }
      else if (act === 'modal-confirm') modalConfirm();
      else if (act === 'modal-pick' && m && m.type === 'add-to-list') addTrackToList(el.dataset.key, m.trackKey);
      else if (act === 'modal-open-url') openExternalUrl(el.dataset.url);
      else if (act === 'artist-bind-confirm') bindArtistHomepage();
      else if (act === 'artist-activity-refresh') refreshArtistActivity();
    });
    root.addEventListener('input', (e) => {
      if (S.modal && e.target.id === 'modal-input') S.modal.name = e.target.value;
      else if (S.modal && e.target.id === 'artist-bind-input') S.modal.bindUrl = e.target.value;
    });
    root.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      if (e.target.id === 'artist-bind-input') { e.preventDefault(); bindArtistHomepage(); }
      else if (e.target.id === 'modal-input' || e.target.id === 'modal-name-input') { e.preventDefault(); modalConfirm(); }
    });
    document.addEventListener('keydown', (e) => {
      if (document.querySelector('#modal-root .dd.open')) { closeAllDropdowns(); return; }
      if (e.key === 'Escape' && S.modal) closeModal();
    });
  }

  // ---------- 曲目右键菜单 ----------

  function placeCtxMenu(el, x, y) {
    if (!el) return;
    el.hidden = false;
    const w = el.offsetWidth, h = el.offsetHeight;
    const left = Math.max(4, Math.min(x, window.innerWidth - w - 4));
    const top = Math.max(4, Math.min(y, window.innerHeight - h - 4));
    el.style.left = left + 'px';
    el.style.top = top + 'px';
  }

  function fillCtxMenu(items) {
    const el = $('#ctx-menu');
    if (!el) return null;
    el.innerHTML = items.map((it) => it.sep
      ? '<div class="ctx-sep"></div>'
      : `<button class="ctx-item ${it.danger ? 'danger' : ''}" data-mact="${it.mact}">${it.label}</button>`).join('');
    return el;
  }

  function showTrackMenu(ctx, key, x, y) {
    const el = $('#ctx-menu');
    if (!el) return;
    const items = [
      { mact: 'menu-play', label: T('播放') },
      { mact: 'menu-add-list', label: T('添加到歌单') },
    ];
    const cur = ctxTracks(ctx).find((t) => t.key === key);
    if (cur && String(cur.artist || '').trim()) {
      items.push({ sep: true });
      items.push({ mact: 'menu-artist', label: T('歌手主页') });
      items.push({ mact: 'menu-artist-activity', label: T('作者动态') });
    }
    if (ctx === 'list') {
      items.push({ sep: true });
      items.push({ mact: 'menu-remove-list', label: T('移出歌单') });
      items.push({ mact: 'menu-remove-delete', label: T('移出歌单并删除文件'), danger: true });
    }
    S.menu = { ctx, key };
    fillCtxMenu(items);
    placeCtxMenu(el, x, y);
  }

  function showNowMenu(row, x, y) {
    if (!row) return;
    const node = row.dataset.node || '';
    if (!node) return;
    const title = row.dataset.title || '';
    const artist = row.dataset.artist || '';
    const items = [
      { mact: 'menu-now-node', label: T('进入该节点的共享歌单') },
    ];
    if (title) {
      items.push({ sep: true });
      items.push({ mact: 'menu-now-play', label: T('播放这首歌') });
    }
    if (String(artist || '').trim()) {
      items.push({ mact: 'menu-now-artist', label: T('歌手主页') });
      items.push({ mact: 'menu-now-activity', label: T('作者动态') });
    }
    S.menu = { ctx: 'now', node, title, artist };
    fillCtxMenu(items);
    placeCtxMenu($('#ctx-menu'), x, y);
  }

  function showMiniMenu(x, y) {
    const cur = S.current && S.current.track;
    const has = !!(cur && cur.key);
    const next = PLAY_MODE_ORDER[(PLAY_MODE_ORDER.indexOf(S.playMode || 'repeat') + 1) % PLAY_MODE_ORDER.length];
    const items = [
      { mact: 'mini-fav', label: (has && cur.favorite) ? T('取消收藏当前歌曲') : T('收藏当前歌曲') },
      { mact: 'mini-mode', label: T('切换播放模式：{mode}', { mode: T(PLAY_MODES[next].label) }) },
      { mact: 'mini-pin', label: S.miniPinned ? T('取消迷你窗口置顶') : T('迷你窗口置顶') },
      { sep: true },
      { mact: 'mini-exit', label: T('退出迷你模式') },
    ];
    S.menu = { ctx: 'mini' };
    fillCtxMenu(items);
    placeCtxMenu($('#ctx-menu'), x, y);
  }

  function closeTrackMenu() {
    const el = $('#ctx-menu');
    if (el) el.hidden = true;
    S.menu = null;
  }

  async function onMenuClick(e) {
    const el = e.target.closest('[data-mact]');
    if (!el) return;
    const m = S.menu;
    closeTrackMenu();
    if (!m) return;
    const act = el.dataset.mact;
    if (act === 'mini-fav') {
      toggleMiniFavorite();
    } else if (act === 'mini-mode') {
      cyclePlayMode();
    } else if (act === 'mini-pin') {
      toggleMiniPinned();
    } else if (act === 'mini-exit') {
      setMiniMode(false);
    } else if (act === 'menu-play') {
      playFromContext(m.ctx, m.key);
    } else if (act === 'menu-now-node') {
      openNodeShared(m.node);
    } else if (act === 'menu-now-play') {
      playNowPlaying({ title: m.title, artist: m.artist });
    } else if (act === 'menu-artist') {
      const track = ctxTracks(m.ctx).find((t) => t.key === m.key);
      if (!track || !String(track.artist || '').trim()) { toast(T('歌曲没有歌手信息')); return; }
      openArtistHomepage(track.artist);
    } else if (act === 'menu-now-artist') {
      openArtistHomepage(m.artist);
    } else if (act === 'menu-artist-activity') {
      const track = ctxTracks(m.ctx).find((t) => t.key === m.key);
      if (!track || !String(track.artist || '').trim()) { toast(T('歌曲没有歌手信息')); return; }
      openArtistActivity(track.artist);
    } else if (act === 'menu-now-activity') {
      openArtistActivity(m.artist);
    } else if (act === 'menu-add-list') {
      openAddToListModal(m.key);
    } else if (act === 'menu-remove-list') {
      if (S.view === 'list' && S.listView && S.listView.key) removeListItem(m.key);
    } else if (act === 'menu-remove-delete') {
      const track = ctxTracks(m.ctx).find((t) => t.key === m.key);
      openModal({
        type: 'confirm-remove-delete',
        title: '移出歌单并删除文件',
        key: m.key,
        name: track ? track.name : T('这首歌'),
        cached: !!(track && track.cached),
      });
    }
  }

  function bindMenuEvents() {
    const el = $('#ctx-menu');
    if (!el) return;
    el.addEventListener('click', onMenuClick);
    // 点击别处（含再次右键）先收起旧菜单
    document.addEventListener('mousedown', (e) => {
      if (S.menu && !e.target.closest('#ctx-menu')) closeTrackMenu();
    }, true);
    window.addEventListener('scroll', () => { if (S.menu) closeTrackMenu(); }, true);
    window.addEventListener('resize', closeTrackMenu);
    window.addEventListener('blur', closeTrackMenu);
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && S.menu) { closeTrackMenu(); e.stopImmediatePropagation(); }
    });
  }

  async function loadFavorites() {
    S.favorites.loading = true;
    if (S.view === 'lists') renderView();
    try {
      const [rt, rp] = await Promise.all([
        api('GET', '/api/favorites?type=tracks'),
        api('GET', '/api/favorites?type=playlists'),
      ]);
      S.favorites.tracks = rt.tracks || [];
      S.favorites.playlists = rp.playlists || [];
    } catch (e) { toast(e.message); }
    S.favorites.loading = false;
    if (S.view === 'lists') renderView();
  }

  // 静默刷新收藏（不显示 loading，不打断滚动）
  async function refreshFavoritesQuiet() {
    try {
      const [rt, rp] = await Promise.all([
        api('GET', '/api/favorites?type=tracks'),
        api('GET', '/api/favorites?type=playlists'),
      ]);
      S.favorites.tracks = rt.tracks || [];
      S.favorites.playlists = rp.playlists || [];
      if (S.view === 'lists') renderView();
    } catch (_) { /* ignore */ }
  }

  async function loadHistory() {
    try {
      const r = await api('GET', '/api/history');
      S.history = r.history || [];
    } catch (e) { toast(e.message); S.history = []; }
    if (S.view === 'history') renderView();
  }

  async function loadP2P() {
    try {
      const r = await api('GET', '/api/p2p/status');
      S.p2p.status = r.status;
      S.p2p.peers = r.peers || [];
      S.p2p.contrib = r.contribution || null;
      S.p2p.connLog = r.conn_log || [];
      S.p2p.error = '';
    } catch (e) {
      S.p2p.error = e.message;
    }
    try {
      S.runtime = await api('GET', '/api/runtime/status');
    } catch (_) { /* 运行状态是可选增强，失败不影响节点页其它内容 */ }
    try {
      const sr = await api('GET', '/api/device-sync/status');
      S.deviceSync = sr.status || null;
    } catch (_) { /* 设备同步状态失败同样不影响节点页 */ }
    try {
      S.health = await api('GET', '/api/p2p/health');
    } catch (_) { /* 健康诊断失败不影响节点页其它内容 */ }
    try {
      S.fp = await api('GET', '/api/fingerprint');
    } catch (_) { /* 指纹状态失败不影响节点页其它内容 */ }
    if (S.view === 'p2p') {
      const ae = document.activeElement;
      const typing = ae && (ae.id === 'peer-card' || ae.id === 'cache-dir-input' || ae.id === 'cache-lib-input' || ae.id === 'cache-limit-input' || ae.id === 'device-sync-key' || ae.id === 'seed-limit-input' || ae.id === 'seed-start-input' || ae.id === 'seed-end-input');
      if (typing || document.querySelector('#view .dd.open')) { renderSideFoot(); return; } // 正在输入或展开下拉时不重绘，避免打断
      renderViewKeepScroll();
    }
    renderSideFoot();
    maybePrefetchShared();
    maybePrefetchNowPlaying();
  }

  async function loadHeat(force = false) {
    if (S.heat.loading) return;
    S.heat.loading = true;
    try {
      const r = await api('GET', '/api/p2p/heat' + (force ? '?refresh=1' : ''));
      S.heat.data = r;
      const map = {};
      for (const t of (r.tracks || [])) {
        if (!t || !t.title) continue;
        map[heatMatchKey(t.title, t.artist || '')] = t;
      }
      S.heat.map = map;
    } catch (_) { /* 热度是可选增强，失败不影响主流程 */ }
    S.heat.loading = false;
    if (S.view !== 'search' && S.view !== 'p2p' && S.view !== 'shared') return;
    if (S.view === 'shared' && S.shared.tab !== 'heat') return;
    if (S.view === 'search' && S.search.loading) return;
    if (S.view === 'p2p' || S.view === 'shared') {
      const ae = document.activeElement;
      if ((ae && (ae.id === 'peer-card' || ae.id === 'cache-dir-input' || ae.id === 'cache-lib-input' || ae.id === 'cache-limit-input' || ae.id === 'device-sync-key' || ae.id === 'seed-limit-input' || ae.id === 'seed-start-input' || ae.id === 'seed-end-input')) || document.querySelector('#view .dd.open')) return;
    }
    const ae = document.activeElement;
    const focusId = (S.view === 'search' && ae && ae.id === 'q') ? 'q' : null;
    const pos = focusId ? ae.selectionStart : null;
    renderViewKeepScroll();
    if (focusId) {
      const input = $('#' + focusId);
      if (input) {
        input.focus();
        if (typeof pos === 'number') { try { input.setSelectionRange(pos, pos); } catch (_) { /* ignore */ } }
      }
    }
  }

  async function loadNowPlaying(force = false) {
    const n = S.now;
    if (n.loading && !force) return;
    n.loading = true;
    const seq = (n.seq || 0) + 1;
    n.seq = seq;
    try {
      const r = await api('GET', '/api/network/now-playing' + (force ? '?refresh=1' : ''));
      if (n.seq !== seq) return;
      n.data = r;
      n.error = '';
      n.at = Date.now();
      n.peerSig = sharedPeerSig();
    } catch (e) {
      if (n.seq !== seq) return;
      n.error = e.message;
    }
    n.loading = false;
    if (S.view !== 'shared' || S.shared.tab !== 'now') return;
    // 右键菜单或弹窗打开时先不重绘，避免打断操作；下一次轮询再更新。
    if (S.menu || document.querySelector('#modal-root .modal') || document.querySelector('#view .dd.open')) return;
    renderViewKeepScroll();
  }

  // 后台预热「正在听」：有在线节点时提前汇总并缓存，打开「正在听」页签直接显示，再由页签内轮询更新。
  function maybePrefetchNowPlaying() {
    const n = S.now;
    if (!sharedPeers().length) {
      // 没有在线节点时不再保留旧缓存，避免之后打开页签先闪出已经下线的节点
      if (!(S.view === 'shared' && S.shared.tab === 'now') && !n.loading) {
        n.data = null;
        n.at = 0;
        n.peerSig = '';
      }
      return;
    }
    if (S.view === 'shared' && S.shared.tab === 'now') return; // 页签内已有更高频的轮询
    if (n.loading) return;
    const sig = sharedPeerSig();
    const peerChanged = n.peerSig && n.peerSig !== sig;
    if (n.at && !peerChanged && Date.now() - n.at < 15000) return;
    loadNowPlaying(false);
  }

  function openNodeShared(node) {
    node = String(node || '').trim();
    if (!node) return;
    closeTrackMenu();
    const s = S.shared;
    s.tab = 'playlists';
    s.node = node;
    s.q = '';
    s.page = 1;
    S.view = 'shared';
    S.sharedDetail = null;
    loadShared(1, false);
  }

  async function playNowPlaying(item) {
    const title = String((item && item.title) || '').trim();
    const artist = String((item && item.artist) || '').trim();
    if (!title) return;
    const q = [title, artist].filter(Boolean).join(' ').trim();
    toast(T('正在查找并播放「{name}」…', { name: title }));
    try {
      const qs = new URLSearchParams({ q, type: 'tracks', page: '1', page_size: '10' });
      const r = await api('GET', '/api/search?' + qs.toString());
      const tracks = Array.isArray(r.tracks) ? r.tracks : [];
      if (!tracks.length) {
        toast(T('没有找到「{name}」的可播放音源', { name: title }));
        return;
      }
      const norm = (v) => String(v == null ? '' : v).trim().toLowerCase().replace(/\s+/g, ' ');
      const wantTitle = norm(title);
      const wantArtist = norm(artist);
      const sameTitle = tracks.filter((t) => norm(t.name) === wantTitle);
      const sameArtist = (list) => list.find((t) => {
        const a = norm(t.artist);
        return !!wantArtist && !!a && (a.includes(wantArtist) || wantArtist.includes(a));
      });
      const best = sameArtist(sameTitle) || sameTitle[0] || sameArtist(tracks) || tracks[0];
      playTrack(best, [best]);
    } catch (e) {
      toast(e.message || T('播放失败'));
    }
  }

  function updateUpdateBadge() {
    const btn = $('#nav-update');
    const dot = $('#nav-update-dot');
    if (!btn || !dot) return;
    const st = S.upd.status;
    const av = st && st.enabled && st.available;
    const has = !!(av && av.version);
    dot.hidden = !has;
    btn.classList.toggle('has-update', has);
    if (has) {
      const tip = T('发现新版本 {v}', { v: av.version });
      btn.title = tip;
      dot.title = tip;
    } else {
      btn.removeAttribute('title');
      dot.removeAttribute('title');
    }
  }

  async function loadUpdate() {
    try {
      const st = await api('GET', '/api/update/status');
      S.upd.status = st;
      S.upd.error = '';
    } catch (e) {
      S.upd.error = e.message;
    }
    updateUpdateBadge();
    if (S.view === 'update') {
      patchUpdateView();
      if (updTaskActive(S.upd.status) && !S.upd.polling) pollUpdate();
    }
  }

  function updTaskActive(st) {
    if (!st) return false;
    if (st.publishing || st.checking) return true;
    const t = st.task;
    return !!(t && (t.state === 'preparing' || t.state === 'downloading' || t.state === 'verifying'));
  }

  async function pollUpdate() {
    if (S.upd.polling) return;
    S.upd.polling = true;
    let lastTask = null;
    let lastPublishing = null;
    try {
      while (true) {
        await sleep(700);
        await loadUpdate();
        const st = S.upd.status || {};
        const ts = st.task ? st.task.state : null;
        if (lastTask && ts && ts !== lastTask) {
          if (st.task && st.task.kind === 'android') {
            // 安卓共享包完全后台静默同步，只在本机更新页显示小进度条，不弹提示。
          } else if (ts === 'ready') toast(T('更新包已下载并校验完成'));
          else if (ts === 'error') toast(T('下载失败：{err}', { err: (st.task && st.task.error) || '' }));
        }
        if (lastPublishing === true && st.publishing === false) {
          if (st.publish_error) toast(T('共享失败：{err}', { err: st.publish_error }));
          else toast(T('当前版本已共享到 Yao 网络'));
        }
        lastTask = ts;
        lastPublishing = !!st.publishing;
        if (!updTaskActive(st)) break;
      }
    } finally {
      S.upd.polling = false;
    }
    await loadUpdate();
  }

  
  async function refreshStatus() {
    try {
      const st = await api('GET', '/api/status');
      S.status = st;
      if (st.platforms && st.platforms.length) S.platforms = st.platforms;
      if (st.settings) S.settings = st.settings;
      if (st.settings && st.settings.ui_style) {
        const serverStyle = normalizeUiStyle(st.settings.ui_style);
        if (S.serverUiStyle && serverStyle !== S.serverUiStyle) {
          S.serverUiStyle = serverStyle;
          applyUiStyle(serverStyle, false);
        }
      }
      if (st.p2p) S.p2p.status = st.p2p;
    } catch (_) { /* 忽略瞬时失败 */ }
    renderSideFoot();
  }

  async function saveSettings(patch) {
    try {
      const st = await api('PUT', '/api/settings', patch);
      S.settings = st;
      toast('设置已保存');
    } catch (e) { toast(e.message); }
    await refreshStatus();
    await loadP2P();
    if (S.view === 'p2p') renderViewKeepScroll();
  }

  function refreshLanguageUi() {
    closeModal();
    closeTrackMenu();
    applyStaticI18n();
    setPlayMode(S.playMode, false);
    renderSideFoot();
    renderView();
    updatePlayer();
    updateBarLyric();
    updateNowPlaying();
    updateUpdateBadge();
    if (S.np.open) {
      renderNapLyric();
      renderNapComments();
      renderNapEq();
    }
  }

  async function setLanguage(lang) {
    const pref = normalizeLangPref(lang);
    if (S.langPref === pref) return;
    S.langPref = pref;
    S.lang = resolveLangPref(pref);
    S.settings = { ...(S.settings || {}), language: pref };
    refreshLanguageUi();
    try {
      const st = await api('PUT', '/api/settings', { language: pref });
      if (st) S.settings = st;
    } catch (e) { toast(e.message); }
  }

  function onSystemLanguageChange() {
    if (S.langPref !== SYSTEM_LANG) return;
    const next = resolveSystemLang();
    if (next === S.lang) return;
    S.lang = next;
    refreshLanguageUi();
  }

  async function pollCacheTask(silent) {
    if (S.cache.polling) return;
    S.cache.polling = true;
    try {
      while (true) {
        await new Promise((r) => setTimeout(r, 600));
        let t = null;
        try {
          const r = await api('GET', '/api/cache/task');
          t = r && r.task;
        } catch (_) { continue; }
        if (!t) break;
        S.cache.task = t;
        if (S.status) {
          S.status.cache = S.status.cache || {};
          S.status.cache.scan = t;
        }
        updateCacheTaskBox();
        if (t.state !== 'running') break;
      }
    } finally {
      S.cache.polling = false;
    }
    const t = S.cache.task;
    await refreshStatus();
    if (t && t.state === 'done' && t.dir) S.cache.input = t.dir;
    if (!silent) {
      if (t && t.state === 'done') toast(t.message || '操作完成');
      else if (t && t.state === 'error') toast(t.error || t.message || '操作失败');
    }
    await loadP2P();
    if (S.view === 'p2p') renderViewKeepScroll();
  }

  async function applyTaskResponse(r) {
    if (r && Array.isArray(r.library_dirs) && S.status && S.status.cache) {
      S.status.cache.library_dirs = r.library_dirs;
    }
    const t = r && r.task;
    S.cache.task = t;
    if (S.status && t) {
      S.status.cache = S.status.cache || {};
      S.status.cache.scan = t;
    }
    if (S.view === 'p2p') renderViewKeepScroll();
    if (t && t.state === 'running') await pollCacheTask();
    else if (t) {
      await refreshStatus();
      await loadP2P();
      if (S.view === 'p2p') renderViewKeepScroll();
    }
  }

  async function startCacheTask(path, body) {
    try {
      const r = await api('POST', path, body);
      await applyTaskResponse(r);
    } catch (e) {
      toast(e.message || '操作失败');
    }
  }

  async function applyCacheDir(raw) {
    const dir = raw === undefined || raw === null ? '' : String(raw).trim();
    S.cache.input = dir;
    await startCacheTask('/api/cache/location', { dir });
  }

  async function rescanCache() {
    await startCacheTask('/api/cache/scan', {});
  }

  async function saveCacheLimit(raw) {
    const s = String(raw === undefined || raw === null ? '' : raw).trim();
    const v = s === '' ? 0 : Number(s);
    if (!isFinite(v) || v < 0) { toast('请输入有效的容量上限（GB，0 或留空表示不限）'); return; }
    const limit = Math.round(v * 100) / 100;
    try {
      const st = await api('PUT', '/api/settings', { cache_limit_gb: limit });
      S.settings = st;
      S.cache.limitInput = null;
      toast(limit > 0 ? T('缓存容量上限已设为 {n} GB', { n: limit }) : '缓存容量上限已关闭（不限）');
    } catch (e) {
      toast(e.message || '保存失败');
    }
    await refreshStatus();
    await loadP2P();
    if (S.view === 'p2p') renderViewKeepScroll();
  }

  async function saveSeedLimit(raw) {
    const s = String(raw === undefined || raw === null ? '' : raw).trim();
    const v = s === '' ? 0 : Number(s);
    if (!isFinite(v) || v < 0 || v > 1048576) { toast(T('请输入 0–1048576 之间的整数（KB/s，0 或留空表示不限）')); return; }
    const limit = Math.round(v);
    try {
      const st = await api('PUT', '/api/settings', { seed_upload_limit_kb: limit });
      S.settings = st;
      S.cache.seedLimitInput = null;
      toast(limit > 0 ? T('做种上传限速已设为 {n} KB/s', { n: limit }) : T('做种上传限速已关闭（不限）'));
    } catch (e) {
      toast(e.message || '保存失败');
    }
    await refreshStatus();
    await loadP2P();
    if (S.view === 'p2p') renderViewKeepScroll();
  }

  async function saveSeedSchedule() {
    const startEl = $('#seed-start-input');
    const endEl = $('#seed-end-input');
    const start = String(startEl ? startEl.value : (S.cache.seedStartInput || S.settings.seed_schedule_start || '')).trim();
    const end = String(endEl ? endEl.value : (S.cache.seedEndInput || S.settings.seed_schedule_end || '')).trim();
    const re = /^([01]\d|2[0-3]):[0-5]\d$/;
    if (!re.test(start) || !re.test(end)) { toast(T('请填写有效的开始和结束时间（HH:MM）')); return; }
    try {
      const st = await api('PUT', '/api/settings', { seed_schedule_start: start, seed_schedule_end: end });
      S.settings = st;
      S.cache.seedStartInput = null;
      S.cache.seedEndInput = null;
      toast(T('做种时段已保存'));
    } catch (e) {
      toast(e.message || '保存失败');
    }
    await refreshStatus();
    await loadP2P();
    if (S.view === 'p2p') renderViewKeepScroll();
  }

  async function addLibraryDir(raw) {
    const dir = raw === undefined || raw === null ? '' : String(raw).trim();
    if (!dir) { toast('请填写要添加的文件夹路径'); return; }
    try {
      const r = await api('POST', '/api/cache/libraries', { dir });
      S.cache.libInput = '';
      await applyTaskResponse(r);
    } catch (e) {
      toast(e.message || '添加文件夹失败');
    }
  }

  async function removeLibraryDir(dir) {
    try {
      const r = await api('POST', '/api/cache/libraries/remove', { dir });
      await applyTaskResponse(r);
    } catch (e) {
      toast(e.message || '移除文件夹失败');
    }
  }

  async function pickCacheDir() {
    try {
      const cur = (S.cache.input !== null && S.cache.input !== undefined)
        ? S.cache.input
        : ((S.status && S.status.cache && S.status.cache.dir) || '');
      const picked = await chooseFolder('选择缓存目录', cur);
      if (picked) {
        S.cache.input = picked;
        const inp = $('#cache-dir-input');
        if (inp) inp.value = picked;
      }
    } catch (e) {
      toast((e && e.message) ? e.message : '无法打开文件夹选择框，请手动输入路径');
    }
  }

  async function pickLibraryDir() {
    try {
      const picked = await chooseFolder('选择本地曲库文件夹', S.cache.libInput || '');
      if (picked) {
        S.cache.libInput = picked;
        const inp = $('#cache-lib-input');
        if (inp) inp.value = picked;
      }
    } catch (e) {
      toast((e && e.message) ? e.message : '无法打开文件夹选择框，请手动输入路径');
    }
  }

  async function addPeer() {
    const input = $('#peer-card');
    const card = (input ? input.value : S.p2p.cardInput).trim();
    if (!card) { toast('请先粘贴对方的见面卡'); return; }
    try {
      const r = await api('POST', '/api/p2p/peers', { card });
      S.p2p.cardInput = '';
      toast(T('已添加节点 {name}，正在连接…', { name: (r.peer && r.peer.name) || (r.peer && r.peer.id || '').slice(0, 8) }));
      await loadP2P();
      renderViewKeepScroll();
    } catch (e) { toast(e.message); }
  }

  // ---------- 事件绑定 ----------

  async function onViewClick(e) {
    const el = e.target.closest('[data-act]');
    if (!el) return;
    const act = el.dataset.act;
    switch (act) {
      case 'heat-refresh': loadHeat(true); break;
      case 'search': doSearch(); break;
      case 'platform':
        S.search.platform = el.dataset.id;
        renderView();
        if (S.search.q) doSearch();
        break;
      case 'stype': {
        const t = el.dataset.id;
        if (S.search.type === t) break;
        S.search.type = t;
        S.search.tracks = [];
        S.search.playlists = [];
        S.search.hasMore = false;
        S.search.page = 1;
        if (S.search.q) doSearch(1); else renderView();
        break;
      }
      case 'page': {
        const p = Number(el.dataset.page) || 0;
        if (p >= 1 && p !== S.search.page) doSearch(p);
        break;
      }
      case 'play': playFromContext(el.dataset.ctx, el.dataset.key); break;
      case 'fav-track': toggleFavTrack(el.dataset.key); break;
      case 'fav-playlist': toggleFavPlaylist(el.dataset.key); break;
      case 'open-playlist': openPlaylist(el.dataset.key, false); break;
      case 'back-search': S.view = 'search'; S.playlistView = null; renderView(); break;
      case 'refresh-playlist': if (S.playlistView) openPlaylist(S.playlistView.key, true); break;
      case 'play-playlist':
        if (S.playlistView && S.playlistView.tracks.length) playTrack(S.playlistView.tracks[0], S.playlistView.tracks);
        break;
      case 'save-playlist-as-list':
        savePlaylistAsList(el.dataset.key);
        break;
      case 'toggle-offline':
        toggleOffline(el.dataset.key, el.dataset.kind || 'playlist');
        break;
      case 'toggle-seed-whitelist':
        toggleSeedWhitelist(el.dataset.key, el.dataset.kind || 'playlist');
        break;
      case 'offline-pause':
        offlineControl('pause');
        break;
      case 'offline-resume':
        offlineControl('resume');
        break;
      case 'offline-retry':
        offlineControl('retry');
        break;
      case 'new-list':
        openModal({ type: 'new-list', title: '新建歌单', name: '' });
        break;
      case 'import-playlist':
        openModal({ type: 'import-playlist', title: '导入歌单' });
        break;
      case 'open-list':
        openList(el.dataset.key);
        break;
      case 'back-lists':
        S.view = 'lists';
        S.listView = null;
        renderView();
        loadLists();
        break;
      case 'play-list':
        if (S.listView && S.listView.tracks.length) playTrack(S.listView.tracks[0], S.listView.tracks);
        break;
      case 'shared-search':
        loadShared(1, false);
        break;
      case 'shared-tab': {
        const tab = el.dataset.id === 'heat' ? 'heat' : (el.dataset.id === 'now' ? 'now' : 'playlists');
        if (S.shared.tab === tab) break;
        S.shared.tab = tab;
        S.view = 'shared';
        if (tab === 'heat') { renderView(); loadHeat(false); }
        else if (tab === 'now') { renderView(); loadNowPlaying(false); }
        else if (S.shared.node) loadShared(1, false);
        else if ((S.shared.allItems || []).length || S.shared.loading) renderView();
        else loadShared(1, false);
        scrollMainTop();
        break;
      }
      case 'shared-clear-node':
        S.shared.node = '';
        S.shared.page = 1;
        loadShared(1, false);
        break;
      case 'shared-refresh':
        loadShared(S.shared.page || 1, true);
        break;
      case 'now-refresh':
        loadNowPlaying(true);
        break;
      case 'now-play':
        playNowPlaying({ title: el.dataset.title || '', artist: el.dataset.artist || '' });
        break;
      case 'shared-page': {
        const sp = Number(el.dataset.page) || 0;
        if (sp >= 1 && sp !== S.shared.page) setSharedPage(sp);
        break;
      }
      case 'open-shared':
        openSharedDetail(el.dataset.node, el.dataset.id, false);
        break;
      case 'back-shared':
        S.view = 'shared';
        S.sharedDetail = null;
        if ((S.shared.allItems || []).length || S.shared.streaming || S.shared.error) renderView();
        else loadShared(1, false);
        break;
      case 'play-shared':
        if (S.sharedDetail && S.sharedDetail.tracks.length) playTrack(S.sharedDetail.tracks[0], S.sharedDetail.tracks);
        break;
      case 'import-shared':
        importSharedPlaylist(el.dataset.node, el.dataset.id);
        break;
      case 'refresh-shared':
        openSharedDetail(el.dataset.node, el.dataset.id, true);
        break;
      case 'radio-play':
        playRadio(el.dataset.id);
        break;
      case 'radio-cat':
        S.radio.cat = el.dataset.cat || '全部';
        document.querySelectorAll('#radio-cats .chip').forEach((b) => {
          b.classList.toggle('on', b.dataset.cat === S.radio.cat);
        });
        renderRadioList();
        break;
      case 'radio-reload':
        loadRadio(true);
        break;
      case 'rename-list':
        if (S.listView && S.listView.list) openModal({ type: 'rename-list', title: '重命名歌单', key: el.dataset.key, name: S.listView.list.name });
        break;
      case 'delete-list':
        if (S.listView && S.listView.list) openModal({ type: 'confirm-delete', title: '删除歌单', key: el.dataset.key, name: S.listView.list.name });
        break;
      case 'add-to-list':
        openAddToListModal(el.dataset.key);
        break;
      case 'play-favsongs':
        if (S.favorites.tracks.length) playTrack(S.favorites.tracks[0], S.favorites.tracks);
        break;
      case 'open-album':
        openAlbum(el.dataset.name, el.dataset.artist);
        break;
      case 'clear-history':
        try { await api('DELETE', '/api/history'); S.history = []; renderView(); toast('已清空播放历史'); } catch (err) { toast(err.message); }
        break;
      case 'feed-refresh':
        loadFeed(true);
        break;
      case 'feed-tab':
        S.feed.tab = el.dataset.tab || 'all';
        renderView();
        break;
      case 'feed-more-news':
        S.feed.newsLimit += 40;
        renderViewKeepScroll();
        break;
      case 'feed-more-releases':
        S.feed.releaseLimit += 24;
        renderViewKeepScroll();
        break;
      case 'feed-artist':
        openArtistActivity(el.dataset.artist);
        break;
      case 'feed-open-url':
        openExternalUrl(el.dataset.url);
        break;
      case 'copy-card': copyText(S.p2p.status ? S.p2p.status.card : ''); break;
      case 'sync-show-qr': {
        const key = S.settings && S.settings.device_sync_key;
        if (!key) { toast(T('尚未生成同步码')); break; }
        openModal({ type: 'device-sync-qr', title: '设备同步二维码' });
        break;
      }
      case 'toggle-list-expand': {
        const key = el.dataset.key || '';
        if (key) {
          S.listExpanded = S.listExpanded || {};
          S.listExpanded[key] = !S.listExpanded[key];
        }
        if (S.view === 'update') patchUpdateView();
        else renderViewKeepScroll();
        break;
      }
      case 'runtime-refresh': loadP2P(); break;
      case 'runtime-trim': {
        try {
          S.runtime = await api('POST', '/api/runtime/trim');
          toast(T('已执行内存回收'));
          if (S.view === 'p2p') renderViewKeepScroll();
        } catch (e) { toast(e.message); }
        break;
      }
      case 'fingerprint-scan': {
        try {
          S.fp = await api('POST', '/api/fingerprint/scan');
          toast(T('已开始后台补算音频指纹'));
          if (S.view === 'p2p') renderViewKeepScroll();
        } catch (e) { toast(e.message); }
        break;
      }
      case 'health-refresh': loadP2P(); break;
      case 'runtime-copy': {
        try {
          const r = await fetch('/api/runtime/diagnostic');
          if (!r.ok) throw new Error('HTTP ' + r.status);
          copyText(await r.text());
        } catch (err) { toast(err.message || '获取诊断信息失败'); }
        break;
      }
      case 'runtime-export': {
        const a = document.createElement('a');
        a.href = '/api/runtime/diagnostic';
        a.download = 'musicnet-diagnostic.json';
        document.body.appendChild(a);
        a.click();
        a.remove();
        break;
      }
      case 'sync-copy-key': copyText(S.settings ? (S.settings.device_sync_key || '') : ''); break;
      case 'sync-save-key': {
        const inp = $('#device-sync-key');
        const val = inp ? inp.value.trim() : '';
        if (!val) { toast(T('请填写同步码')); break; }
        await saveSettings({ device_sync_key: val, device_sync_enabled: true });
        break;
      }
      case 'sync-regenerate': {
        if (!window.confirm(T('重新生成同步码后，其他设备需要重新粘贴新同步码才能同步，确定继续？'))) break;
        try {
          const r = await api('POST', '/api/device-sync/regenerate');
          if (r.settings) S.settings = r.settings;
          toast(T('已生成新的同步码'));
          await refreshStatus();
          await loadP2P();
        } catch (err) { toast(err.message); }
        break;
      }
      case 'sync-now': {
        try {
          await api('POST', '/api/device-sync/sync');
          toast(T('已触发同步'));
          setTimeout(loadP2P, 1500);
        } catch (err) { toast(err.message); }
        break;
      }
      case 'add-peer': addPeer(); break;
      case 'remove-peer':
        try { await api('DELETE', '/api/p2p/peers/' + encodeURIComponent(el.dataset.id)); toast('已移除节点'); } catch (err) { toast(err.message); }
        loadP2P();
        break;
      case 'refresh-peer': {
        el.disabled = true;
        try {
          const r = await api('POST', '/api/p2p/peers/' + encodeURIComponent(el.dataset.id) + '/refresh');
          toast(T('目录已刷新：该节点缓存 {n} 首', { n: r.tracks }));
        } catch (err) { toast(err.message); }
        el.disabled = false;
        loadP2P();
        break;
      }
      case 'publish-now':
        try { await api('POST', '/api/p2p/publish'); toast('已请求重新发布共享目录'); setTimeout(loadP2P, 1500); } catch (err) { toast(err.message); }
        break;
      case 'save-discovery': {
        const inp = $('#discovery-url');
        await saveSettings({ discovery_url: inp ? inp.value.trim() : '' });
        break;
      }
      case 'cache-pick-dir':
        await pickCacheDir();
        break;
      case 'cache-apply-dir': {
        const inp = $('#cache-dir-input');
        const val = inp ? inp.value : (S.cache.input || '');
        await applyCacheDir(val);
        break;
      }
      case 'cache-rescan':
        await rescanCache();
        break;
      case 'cache-add-lib': {
        const inp = $('#cache-lib-input');
        const val = inp ? inp.value : (S.cache.libInput || '');
        await addLibraryDir(val);
        break;
      }
      case 'cache-pick-lib':
        await pickLibraryDir();
        break;
      case 'cache-remove-lib':
        await removeLibraryDir(el.dataset.dir || '');
        break;
      case 'cache-save-limit': {
        const inp = $('#cache-limit-input');
        await saveCacheLimit(inp ? inp.value : (S.cache.limitInput || ''));
        break;
      }
      case 'seed-save-limit': {
        const inp = $('#seed-limit-input');
        await saveSeedLimit(inp ? inp.value : (S.cache.seedLimitInput || ''));
        break;
      }
      case 'seed-save-schedule':
        await saveSeedSchedule();
        break;
      case 'cache-default-dir':
        await applyCacheDir('');
        break;
      case 'upd-check': {
        el.disabled = true;
        try {
          await api('POST', '/api/update/check');
        } catch (err) {
          toast(err.message);
        }
        await loadUpdate();
        if (S.view === 'update') patchUpdateView();
        if (updTaskActive(S.upd.status)) pollUpdate();
        break;
      }
      case 'upd-download': {
        const av = S.upd.status && S.upd.status.available;
        if (!av) {
          toast(T('没有可下载的更新版本，请先检查更新'));
          break;
        }
        el.disabled = true;
        try {
          const r = await api('POST', '/api/update/download', { version: av.version, hash: av.hash, kind: 'windows' });
          if (r && r.status) S.upd.status = r.status;
          if (S.view === 'update') patchUpdateView();
          pollUpdate();
        } catch (err) {
          el.disabled = false;
          toast(err.message);
        }
        break;
      }
      case 'upd-install': {
        el.disabled = true;
        try {
          await api('POST', '/api/update/install', {});
          toast(T('已准备安装，正在自动关闭并安装新版本…'));
          setTimeout(() => {
            const rt = window.runtime;
            if (rt && typeof rt.Quit === 'function') {
              try { rt.Quit(); return; } catch (_) { /* ignore */ }
            }
            try { window.close(); } catch (_) { /* ignore */ }
          }, 1200);
        } catch (err) {
          el.disabled = false;
          toast(err.message);
        }
        break;
      }
      case 'about-reload':
        await loadAbout(true);
        break;
      case 'install-pwa':
        await triggerPwaInstall();
        break;
      case 'open-help':
        openHelpModal();
        break;
      case 'open-changelog':
        openChangelogModal();
        break;
      default: break;
    }
  }

  async function onChange(e) {
    const el = e.target.closest('[data-act]');
    if (!el) return;
    if (el.dataset.act === 'toggle-seeding') await saveSettings({ seeding: el.checked });
    else if (el.dataset.act === 'toggle-seed-schedule') await saveSettings({ seed_schedule_enabled: el.checked });
    else if (el.dataset.act === 'toggle-seed-whitelist') await saveSettings({ seed_whitelist_enabled: el.checked });
    else if (el.dataset.act === 'toggle-seed-whitelist-local') await saveSettings({ seed_whitelist_include_local: el.checked });
    else if (el.dataset.act === 'toggle-p2p') await saveSettings({ p2p_enabled: el.checked });
    else if (el.dataset.act === 'toggle-share-now') await saveSettings({ share_now_playing: el.checked });
    else if (el.dataset.act === 'toggle-device-sync') await saveSettings({ device_sync_enabled: el.checked });
  }

  // 浏览器模式：通过 SSE 维持界面在线状态，关闭浏览器窗口约 5 秒后本地服务自动退出。
  const browserSession = { es: null, retryTimer: 0 };

  async function triggerPwaInstall() {
    if (isTempAppWindow()) {
      try {
        const res = await fetch('/api/browser/install-window', { method: 'POST' });
        if (!res.ok) throw new Error('install window failed');
        closeModal();
      } catch (_) {
        toast(T('安装未能启动，请使用浏览器菜单中的“安装应用”'));
      }
      return;
    }
    if (isStandaloneDisplay()) {
      toast(T('已作为桌面应用运行'));
      closeModal();
      return;
    }
    const dp = pwaState.deferred;
    if (!dp) {
      toast(T('当前浏览器没有提供安装入口，请使用 Edge/Chrome 地址栏的“安装应用”'));
      return;
    }
    closeModal();
    pwaState.deferred = null;
    try {
      dp.prompt();
      await dp.userChoice;
    } catch (_) {
      toast(T('安装未能启动，请使用浏览器菜单中的“安装应用”'));
    }
    // 首次引导只弹一次；之后仍可通过侧栏/关于页按钮重新安装
    markPwaPromptDismissed();
    renderSideFoot();
    if (S.view === 'about') renderView();
  }

  // 浏览器模式 / PWA：注册 Service Worker，监听安装提示，并接管
  // Window Controls Overlay 无边框窗口的顶部可拖动标题栏。
  function setupPwaMode() {
    if (!isBrowserMode()) return;
    let installGuide = false;
    try { installGuide = new URLSearchParams(window.location.search).get('install') === '1'; } catch (_) { /* ignore */ }
    if (isStandaloneDisplay()) pwaState.installed = true;
    const wco = navigator.windowControlsOverlay;
    if (wco) {
      const syncWco = () => document.body.classList.toggle('wco', !!wco.visible);
      try { wco.addEventListener('geometrychange', syncWco); } catch (_) { /* ignore */ }
      syncWco();
    }
    if ('serviceWorker' in navigator) {
      try { navigator.serviceWorker.register('/sw.js').catch(() => {}); } catch (_) { /* ignore */ }
    }
    window.addEventListener('beforeinstallprompt', (e) => {
      if (isStandaloneDisplay()) return;
      e.preventDefault();
      pwaState.deferred = e;
      renderSideFoot();
      if (S.view === 'about') renderView();
      if (installGuide && !pwaPromptDismissed() && !pwaState.promptShown && !S.modal) {
        pwaState.promptShown = true;
        setTimeout(() => {
          if (pwaState.deferred && !isStandaloneDisplay() && !S.modal && !S.np.open) {
            openModal({ type: 'install-pwa', title: '安装桌面应用' });
          }
        }, 600);
      }
    });
    window.addEventListener('appinstalled', () => {
      pwaState.deferred = null;
      pwaState.installed = true;
      markPwaPromptDismissed();
      if (S.modal && S.modal.type === 'install-pwa') closeModal();
      toast(T('已安装桌面应用，可从开始菜单或桌面启动；点击标题栏右上角的 ^ 可隐藏标题栏'));
      renderSideFoot();
      if (S.view === 'about') renderView();
    });
  }

  function setupBrowserSession() {
    if (!isBrowserMode()) return;
    document.body.classList.add('browser');
    const scheduleRetry = () => {
      clearTimeout(browserSession.retryTimer);
      browserSession.retryTimer = setTimeout(connect, 2000);
    };
    const connect = () => {
      let es;
      try {
        es = new EventSource('/api/browser/presence');
      } catch (_) {
        scheduleRetry();
        return;
      }
      browserSession.es = es;
      es.onerror = () => {
        try { es.close(); } catch (_) { /* ignore */ }
        if (browserSession.es === es) browserSession.es = null;
        scheduleRetry();
      };
    };
    connect();
  }

  // 桌面端无边框窗口控制：合并到主界面右上角（浏览器/headless 下隐藏）
  function setupWindowChrome() {
    const btnMin = $('#win-min');
    const btnMax = $('#win-max');
    const btnClose = $('#win-close');
    if (btnMin) btnMin.innerHTML = ICON.winMin;
    if (btnMax) btnMax.innerHTML = ICON.winMax;
    if (btnClose) btnClose.innerHTML = ICON.winClose;
    const rt = window.runtime;
    if (!rt || typeof rt.WindowMinimise !== 'function' || !rt.WindowToggleMaximise || !rt.Quit) return;
    document.body.classList.add('desktop');
    const syncMaxIcon = async () => {
      try {
        const maxed = await rt.WindowIsMaximised();
        document.body.classList.toggle('win-maximized', !!maxed);
        if (btnMax) {
          btnMax.innerHTML = maxed ? ICON.winRestore : ICON.winMax;
          btnMax.title = maxed ? T('还原') : T('最大化');
          btnMax.setAttribute('aria-label', maxed ? T('还原') : T('最大化'));
        }
      } catch (_) { /* ignore */ }
    };
    let maxTimer = 0;
    const scheduleSyncMax = () => { clearTimeout(maxTimer); maxTimer = setTimeout(syncMaxIcon, 80); };
    let winAnimTimer = 0;
    const toggleMaximise = () => {
      const smooth = isGlassUiStyle(document.body.dataset.skin);
      if (smooth) {
        document.body.classList.add('win-animating');
        // 先强制应用无模糊样式，再触发窗口动画，避免动画开头几帧仍在校验毛玻璃
        void document.body.offsetWidth;
        clearTimeout(winAnimTimer);
        winAnimTimer = setTimeout(() => {
          document.body.classList.remove('win-animating');
          if (isGlassUiStyle(document.body.dataset.skin)) applyWindowCornerForce();
        }, 340);
      }
      const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
      if (bridge && typeof bridge.ToggleMaximise === 'function') {
        try {
          const p = bridge.ToggleMaximise();
          if (p && typeof p.catch === 'function') p.catch(() => { rt.WindowToggleMaximise(); });
        } catch (_) { rt.WindowToggleMaximise(); }
      } else {
        rt.WindowToggleMaximise();
      }
      scheduleSyncMax();
    };
    const applyWindowCornerForce = () => {
      const bridge = window.go && window.go.main && window.go.main.DesktopBridge;
      if (bridge && typeof bridge.SetWindowCornerRadius === 'function') {
        try {
          const p = bridge.SetWindowCornerRadius(isGlassUiStyle(document.body.dataset.skin) ? 24 : 0);
          if (p && typeof p.catch === 'function') p.catch(() => {});
        } catch (_) { /* ignore */ }
      }
    };
    btnMin.addEventListener('click', () => rt.WindowMinimise());
    btnMax.addEventListener('click', toggleMaximise);
    btnClose.addEventListener('click', () => rt.Quit());
    window.addEventListener('resize', scheduleSyncMax);
    // 双击可拖动区域（顶部拖动条 / 侧栏空白 / 页面标题区）切换最大化/还原
    document.addEventListener('dblclick', (e) => {
      if (e.target.closest('button, a, input, select, textarea, [role="button"]')) return;
      if (!e.target.closest('.side, #win-drag, .view-head')) return;
      toggleMaximise();
    });
    syncMaxIcon();
  }

  function bindEvents() {
    setupWindowChrome();
    setupPwaMode();
    setupBrowserSession();
    // Smooth 风格：从点击位置扩散的光晕反馈（借鉴 Smooth 的触控/指针反馈）
    document.addEventListener('pointerdown', (e) => {
      if (!document.body || document.body.dataset.skin !== 'smooth') return;
      if (window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
      const target = e.target && e.target.closest ? e.target.closest('button, .pl-card, .radio-card, .now-row') : null;
      if (!target || target.disabled) return;
      const r = target.getBoundingClientRect();
      if (!r.width || !r.height) return;
      const ripple = document.createElement('span');
      ripple.className = 'sm-ripple';
      ripple.style.left = (e.clientX - r.left) + 'px';
      ripple.style.top = (e.clientY - r.top) + 'px';
      const size = Math.max(r.width, r.height) * 2.2;
      ripple.style.width = size + 'px';
      ripple.style.height = size + 'px';
      target.appendChild(ripple);
      setTimeout(() => ripple.remove(), 620);
    }, true);
    document.querySelectorAll('#nav button').forEach((b) => {
      b.addEventListener('click', () => setView(b.dataset.view));
    });
    const view = $('#view');
    view.addEventListener('click', onViewClick);
    view.addEventListener('change', onChange);
    const sideFoot = $('#side-foot');
    if (sideFoot) {
      sideFoot.addEventListener('click', (e) => {
        const inst = e.target.closest('#side-install-btn');
        if (inst) { e.stopPropagation(); triggerPwaInstall(); return; }
        const styleBtn = e.target.closest('#style-btn');
        if (styleBtn) { e.stopPropagation(); toggleStyleMenu(); return; }
        const styleOpt = e.target.closest('.style-opt');
        if (styleOpt) {
          e.stopPropagation();
          closeStyleMenu();
          applyUiStyle(styleOpt.dataset.styleId);
          return;
        }
        const btn = e.target.closest('#lang-btn');
        if (btn) { e.stopPropagation(); toggleLangMenu(); return; }
        const opt = e.target.closest('.lang-opt');
        if (opt) {
          e.stopPropagation();
          closeLangMenu();
          setLanguage(opt.dataset.lang);
        }
      });
    }
    document.addEventListener('click', (e) => {
      if (!e.target.closest || !e.target.closest('#lang-row')) closeLangMenu();
      if (!e.target.closest || !e.target.closest('#style-row')) closeStyleMenu();
      if (!e.target.closest || !e.target.closest('.eq-wrap')) closeEqMenu();
      const t = e.target;
      if (!t || !t.closest) { closeAllDropdowns(); return; }
      const dd = t.closest('.dd');
      if (!dd) { closeAllDropdowns(); return; }
      const toggle = t.closest('[data-dd-toggle]');
      if (toggle) { e.stopPropagation(); toggleDropdown(dd); return; }
      const opt = t.closest('.dd-opt');
      if (opt) { e.stopPropagation(); selectDropdownOption(dd, opt); return; }
      closeAllDropdowns(dd);
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        closeLangMenu(); closeStyleMenu(); closeEqMenu(); closeAllDropdowns();
        if (S.miniMode && !S.modal && !S.menu) setMiniMode(false);
        return;
      }
      if (!S.miniMode || S.modal || S.menu) return;
      const tag = ((e.target && e.target.tagName) || '').toLowerCase();
      if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
      if (e.code === 'Space') { e.preventDefault(); togglePlayPause(); return; }
      if (e.key === 'ArrowLeft') { e.preventDefault(); if (!e.repeat) prevTrack(); return; }
      if (e.key === 'ArrowRight') { e.preventDefault(); if (!e.repeat) nextTrack(); return; }
      if (e.ctrlKey && e.key === 'ArrowUp') { e.preventDefault(); adjustVolume(5, true); return; }
      if (e.ctrlKey && e.key === 'ArrowDown') { e.preventDefault(); adjustVolume(-5, true); return; }
    });
    view.addEventListener('input', (e) => {
      if (e.target.id === 'peer-card') S.p2p.cardInput = e.target.value;
      else if (e.target.id === 'cache-dir-input') S.cache.input = e.target.value;
      else if (e.target.id === 'cache-lib-input') S.cache.libInput = e.target.value;
      else if (e.target.id === 'cache-limit-input') S.cache.limitInput = e.target.value;
      else if (e.target.id === 'seed-limit-input') S.cache.seedLimitInput = e.target.value;
      else if (e.target.id === 'seed-start-input') S.cache.seedStartInput = e.target.value;
      else if (e.target.id === 'seed-end-input') S.cache.seedEndInput = e.target.value;
            else if (e.target.id === 'q') {
        S.search.q = e.target.value;
        if (!S.search.q.trim() && S.search.searched) {
          S.search.searched = false;
          S.search.loading = false;
          renderFeedKeepFocus();
        }
      }
      else if (e.target.id === 'shared-q') S.shared.q = e.target.value;
      else if (e.target.id === 'radio-q') { S.radio.q = e.target.value; renderRadioList(); }
    });
    view.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && e.target.id === 'q') { e.preventDefault(); doSearch(); }
      else if (e.key === 'Enter' && e.target.id === 'shared-q') { e.preventDefault(); loadShared(1, false); }
      else if (e.key === 'Enter' && e.target.id === 'peer-card') { e.preventDefault(); addPeer(); }
      else if (e.key === 'Enter' && e.target.id === 'cache-dir-input') {
        e.preventDefault();
        const inp = e.target;
        applyCacheDir(inp ? inp.value : (S.cache.input || ''));
      } else if (e.key === 'Enter' && e.target.id === 'cache-lib-input') {
        e.preventDefault();
        const inp = e.target;
        addLibraryDir(inp ? inp.value : (S.cache.libInput || ''));
      } else if (e.key === 'Enter' && e.target.id === 'cache-limit-input') {
        e.preventDefault();
        const inp = e.target;
        saveCacheLimit(inp ? inp.value : (S.cache.limitInput || ''));
      } else if (e.key === 'Enter' && e.target.id === 'seed-limit-input') {
        e.preventDefault();
        const inp = e.target;
        saveSeedLimit(inp ? inp.value : (S.cache.seedLimitInput || ''));
      } else if (e.key === 'Enter' && (e.target.id === 'seed-start-input' || e.target.id === 'seed-end-input')) {
        e.preventDefault();
        saveSeedSchedule();
      }
    });
    // 曲目右键菜单
    view.addEventListener('contextmenu', (e) => {
      const nowRow = e.target.closest('.now-row');
      if (nowRow) {
        e.preventDefault();
        showNowMenu(nowRow, e.clientX, e.clientY);
        return;
      }
      const row = e.target.closest('.track-row');
      if (!row) { if (S.menu) closeTrackMenu(); return; }
      e.preventDefault();
      showTrackMenu(row.dataset.ctx || 'search', row.dataset.key, e.clientX, e.clientY);
    });
    bindModalEvents();
    bindMenuEvents();

    // 播放器控制
    $('#p-prev').innerHTML = ICON.prev;
    $('#p-next').innerHTML = ICON.next;
    $('#p-mute').innerHTML = ICON.vol;
    $('#p-play').innerHTML = ICON.play;
    let savedMode = 'repeat';
    try { savedMode = localStorage.getItem('musicnet.playMode') || 'repeat'; } catch (_) { /* ignore */ }
    setPlayMode(savedMode, false);
    $('#p-mode').addEventListener('click', cyclePlayMode);

    // 单曲播放界面（点击底栏歌曲封面/信息进入）
    $('#np-close').innerHTML = ICON.chevronDown;
    $('#np-close').addEventListener('click', closeNowPlaying);
    // 底栏歌词开关
    let savedLrc = false;
    try { savedLrc = localStorage.getItem('musicnet.showLyric') === '1'; } catch (_) { /* ignore */ }
    S.showLyric = savedLrc;
    updateBarLyric();
    $('#p-lrc').addEventListener('click', () => setShowLyric(!S.showLyric));
    // 播放增强：响度均衡 / 淡入淡出 / 续播进度 / 队列恢复
    let savedNorm = false, savedFade = 0;
    try {
      savedNorm = localStorage.getItem('musicnet.normEnabled') === '1';
      savedFade = Number(localStorage.getItem('musicnet.fadeSec')) || 0;
    } catch (_) { /* ignore */ }
    S.fadeSec = [3, 5].includes(savedFade) ? savedFade : 0;
    S.tmpNorm = savedNorm;
    loadPositions();
    restorePlayerState();
    // 音效模式
    let savedEq = 'off';
    try { savedEq = localStorage.getItem('musicnet.eqPreset') || 'off'; } catch (_) { /* ignore */ }
    setEqPreset(savedEq, false, true);
    if (savedNorm) setNorm(true, false, true);
    updateEqUi();
    $('#p-eq').addEventListener('click', (e) => { e.stopPropagation(); toggleEqMenu(); });
    // 迷你 / 桌面歌词模式
    const pMini = $('#p-mini');
    if (pMini) {
      pMini.innerHTML = ICON.chevronDown;
      pMini.addEventListener('click', () => setMiniMode(!S.miniMode));
    }
    const miniExit = $('#mini-exit');
    if (miniExit) {
      miniExit.addEventListener('click', (e) => { e.stopPropagation(); setMiniMode(false); });
    }
    const miniFav = $('#p-mini-fav');
    if (miniFav) {
      miniFav.innerHTML = ICON.heart;
      miniFav.addEventListener('click', (e) => { e.stopPropagation(); toggleMiniFavorite(); });
    }
    const playerEl = $('.player');
    if (playerEl) {
      playerEl.addEventListener('wheel', (e) => {
        if (!S.miniMode) return;
        e.preventDefault();
        adjustVolume(e.deltaY < 0 ? 5 : -5, true);
      }, { passive: false });
      playerEl.addEventListener('dblclick', (e) => {
        if (!S.miniMode) return;
        if (e.target.closest('button, input, #ctx-menu')) return;
        setMiniMode(false);
      });
      playerEl.addEventListener('contextmenu', (e) => {
        if (!S.miniMode) return;
        e.preventDefault();
        showMiniMenu(e.clientX, e.clientY);
      });
    }
    let savedMini = false;
    let savedMiniPinned = true;
    try {
      savedMini = localStorage.getItem('musicnet.miniMode') === '1';
      savedMiniPinned = localStorage.getItem('musicnet.miniPinned') !== '0';
    } catch (_) { /* ignore */ }
    S.miniPinned = savedMiniPinned;
    updateMiniFavUi();
    if (savedMini) setMiniMode(true, false);
    setupMediaSession();
    const eqMenu = $('#eq-menu');
    if (eqMenu) {
      eqMenu.addEventListener('click', (e) => {
        const ext = e.target.closest('[data-play-opt]');
        if (ext) {
          e.stopPropagation();
          if (ext.dataset.playOpt === 'norm') setNorm(!S.normEnabled);
          else if (ext.dataset.playOpt === 'fade') cycleFadeSec();
          return;
        }
        const opt = e.target.closest('[data-eq-preset]');
        if (!opt) return;
        e.stopPropagation();
        chooseEqPreset(opt.dataset.eqPreset);
      });
    }
    const npEq = $('#np-eq');
    if (npEq) {
      npEq.addEventListener('click', (e) => {
        const ext = e.target.closest('[data-play-opt]');
        if (ext) {
          if (ext.dataset.playOpt === 'norm') setNorm(!S.normEnabled);
          else if (ext.dataset.playOpt === 'fade') cycleFadeSec();
          return;
        }
        const opt = e.target.closest('[data-eq-preset]');
        if (!opt) return;
        chooseEqPreset(opt.dataset.eqPreset);
      });
    }
    document.addEventListener('pointerdown', () => resumeEqAudio(), true);
    document.addEventListener('keydown', () => resumeEqAudio(), true);
    const nowBox = $('#p-now');
    if (nowBox) {
      nowBox.addEventListener('click', () => { if (!S.miniMode) openNowPlaying(); });
      nowBox.addEventListener('keydown', (e) => {
        if (S.miniMode) return;
        if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openNowPlaying(); }
      });
    }
    document.querySelectorAll('.np-tab').forEach((b) => {
      b.addEventListener('click', () => setNapTab(b.dataset.tab));
    });
    const lyricBox = $('#np-lyric');
    if (lyricBox) {
      lyricBox.addEventListener('click', (e) => {
        const line = e.target.closest('.ly-line');
        if (!line) return;
        const cur = S.current;
        if (!cur || !cur.hash || S.prep.active) return;
        const t = Number(line.dataset.t);
        if (!isFinite(t)) return;
        try { audio.currentTime = t; } catch (_) { /* ignore */ }
        if (audio.paused) audio.play().catch(() => {});
        syncLyric(true);
      });
      // 用户手动滚动歌词时暂停自动跟随 3 秒
      lyricBox.addEventListener('wheel', () => { S.lyric.lockedUntil = Date.now() + 3000; }, { passive: true });
      lyricBox.addEventListener('touchmove', () => { S.lyric.lockedUntil = Date.now() + 3000; }, { passive: true });
    }
    const commentsBox = $('#np-comments');
    if (commentsBox) {
      commentsBox.addEventListener('click', (e) => {
        if (!e.target.closest('#cm-refresh')) return;
        const cur = S.current;
        if (cur && cur.track) loadComments(cur.track.key, true);
      });
    }
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && S.np.open && !S.modal && !S.menu) closeNowPlaying();
    });

    $('#p-play').addEventListener('click', togglePlayPause);
    $('#p-next').addEventListener('click', () => nextTrack());
    $('#p-prev').addEventListener('click', () => prevTrack());

    let seeking = false;
    const seek = $('#p-seek');
    seek.addEventListener('input', () => {
      seeking = true;
      updateSeekFill(seek);
      if (audio.duration) $('#p-cur').textContent = fmtTime(audio.currentTime);
    });
    seek.addEventListener('change', () => {
      if (audio.duration) audio.currentTime = (seek.value / 1000) * audio.duration;
      seeking = false;
    });

    const vol = $('#p-vol');
    baseVolume = Number(vol.value) / 100 || 0.8;
    if (S.normEnabled) { /* 音频图在首次播放时创建 */ }
    applyFadeVolume();
    vol.addEventListener('input', () => {
      setBaseVolume(Number(vol.value) / 100, { osd: false });
    });
    $('#p-mute').addEventListener('click', () => {
      audio.muted = !audio.muted;
      updateMuteBtn();
    });

    audio.addEventListener('play', () => {
      resumeEqAudio();
      S.playing = true;
      if (S.current && S.current.kind === 'radio') { S.prep.error = ''; }
      if (fadeFactor < 0.9) fadeTo(1, 360);
      updatePlayerProgress();
      refreshPlayingRows();
      reportNowPlaying();
      applyPendingSeek();
    });
    audio.addEventListener('pause', () => {
      S.playing = false;
      rememberCurrentPosition(true);
      if (S.current && S.current.kind === 'radio') S.radio.buffering = false;
      updatePlayerProgress();
      refreshPlayingRows();
      reportNowPlaying();
    });
    audio.addEventListener('ended', () => {
      if (S.current && S.current.kind === 'radio') {
        const station = S.current.station || findRadioStation(S.current.stationId);
        if (station) {
          radioRetryCount++;
          if (radioRetryCount <= 2) radioScheduleRetry(station, 600);
          else radioFail(station, '电台直播已断开，点击播放按钮重新连接');
        }
        return;
      }
      if (S.current && S.current.stream && S.prep.active) return;
      nextTrack(true);
    });
    audio.addEventListener('error', handleRadioAudioError);
    audio.addEventListener('waiting', () => {
      if (S.current && S.current.kind === 'radio') { S.radio.buffering = true; updatePlayerProgress(); }
    });
    audio.addEventListener('playing', () => {
      if (S.current && S.current.kind === 'radio') {
        S.playing = true; S.radio.buffering = false; S.prep.error = ''; radioRetryCount = 0;
        updatePlayerProgress(); refreshPlayingRows();
      } else {
        // 真正开始出声才算本次播放成功，清零连续失败计数。
        S.failStreak = 0;
      }
    });
    audio.addEventListener('loadedmetadata', () => {
      if (S.current && S.current.kind === 'radio') return;
      if (audio.duration && isFinite(audio.duration)) $('#p-dur').textContent = fmtTime(audio.duration);
      applyPendingSeek();
    });
    audio.addEventListener('timeupdate', () => {
      if (S.current && S.current.kind === 'radio') {
        if (!seeking) $('#p-cur').textContent = fmtTime(audio.currentTime || 0);
        return;
      }
      if (!seeking) {
        if (audio.duration && isFinite(audio.duration)) {
          seek.value = String(Math.round((audio.currentTime / audio.duration) * 1000));
          updateSeekFill(seek);
          $('#p-cur').textContent = fmtTime(audio.currentTime);
        }
      }
      if (S.np.open && S.np.tab === 'lyric') syncLyric(false);
      if (S.showLyric || S.miniMode) updateBarLyric();
      applyPendingSeek();
      if (S.playing && !S.prep.active && audio.duration && isFinite(audio.duration)) {
        const remain = audio.duration - audio.currentTime;
        if (remain > 0 && remain < 16) prefetchNextTrack();
        if (S.fadeSec > 0 && remain <= S.fadeSec && remain > 0.15 && S.playMode !== 'single') startCrossfade();
        if (Date.now() - lastStateSaveAt > 5000) savePlayerState();
      }
      if (S.playing) rememberCurrentPosition(false);
    });
  }

  let lastPlayingKey = null;
  function refreshPlayingRows() {
    const curKey = S.current && S.current.track ? S.current.track.key : null;
    document.querySelectorAll('.track-row').forEach((row) => {
      const isCur = curKey && row.dataset.key === curKey;
      row.classList.toggle('playing', !!isCur);
      const eq = row.querySelector('.eq');
      if (eq) eq.classList.toggle('paused', !S.playing);
    });
    if (lastPlayingKey !== curKey) {
      lastPlayingKey = curKey;
    }
  }

  function setView(v) {
    closeLangMenu();
    closeStyleMenu();
    if (v === 'feed') v = 'search';
    S.view = v;
    S.playlistView = null;
    S.listView = null;
    S.sharedDetail = null;
    S.playlistFrom = null;
    renderView();
    if (v === 'lists') { loadLists(); loadFavorites(); loadOffline(); loadWhitelist(); }
    else if (v === 'shared') { loadShared(1, false); if (S.shared.tab === 'heat') loadHeat(false); else if (S.shared.tab === 'now') loadNowPlaying(false); }
    else if (v === 'radio') loadRadio();
    else if (v === 'history') loadHistory();
    else if (v === 'p2p') loadP2P();
    else if (v === 'update') { loadUpdate(); pollUpdate(); }
    else if (v === 'about') loadAbout();
    else if (v === 'search') { loadFeed(false); loadHeat(false); }
    scrollMainTop();
  }

  // ---------- 启动 ----------

  async function init() {
    S.uiStyle = readUiStyle();
    applyUiStyle(S.uiStyle, false);
    bindEvents();
    window.addEventListener('languagechange', onSystemLanguageChange);
    await refreshStatus();
    const st = S.status;
    if (st) {
      S.platforms = st.platforms || [];
      S.settings = st.settings || S.settings;
      // 界面主题以服务端设置为准；首次从旧版本本地偏好迁移时，把本地主题补写到服务端。
      const serverStyle = normalizeUiStyle(S.settings.ui_style);
      let localStyle = '';
      try { localStyle = normalizeUiStyle(localStorage.getItem(UI_STYLE_KEY) || ''); } catch (_) { /* ignore */ }
      if (serverStyle === 'default' && localStyle && localStyle !== 'default') {
        api('PUT', '/api/settings', { ui_style: localStyle }).then((r) => { if (r && r.ui_style) S.settings.ui_style = r.ui_style; }).catch(() => {});
        S.serverUiStyle = localStyle;
      } else if (serverStyle !== S.uiStyle) {
        applyUiStyle(serverStyle, false);
        S.serverUiStyle = serverStyle;
      } else {
        S.serverUiStyle = serverStyle;
      }
      S.langPref = normalizeLangPref(S.settings.language);
      S.lang = resolveLangPref(S.langPref);
      S.search.platform = S.settings.platform || (S.platforms[0] && S.platforms[0].id) || 'netease';
    }
    applyStaticI18n();
    S.search.q = '';
    renderView();
    renderSideFoot();
    updatePlayer();
    // 拉起一次节点状态（侧栏在线数）、已有单曲热度，并加载搜索页默认动态流
    loadP2P();
    loadHeat(false);
    loadFeed(false);
    loadUpdate();
    const initScan = S.status && S.status.cache && S.status.cache.scan;
    if (initScan && initScan.state === 'running') pollCacheTask(true);
    setInterval(async () => {
      // 窗口最小化 / 被遮挡到不可见时跳过轮询与重绘，避免后台空转消耗 CPU 和网络。
      if (document.hidden) return;
      await refreshStatus();
      if (S.view === 'p2p' || !S.p2p.status) await loadP2P();
      else if (S.view === 'update') { /* 更新页由自身轮询刷新 */ }
      else {
        try {
          const r = await api('GET', '/api/p2p/status');
          S.p2p.status = r.status;
          S.p2p.peers = r.peers || [];
          S.p2p.contrib = r.contribution || null;
          S.p2p.connLog = r.conn_log || [];
          renderSideFoot();
        } catch (_) { /* ignore */ }
      }
      maybePrefetchShared();
      maybePrefetchNowPlaying();
      if (S.view === 'history') { /* 不自动重绘，避免打断浏览 */ }
      if (S.view === 'shared' && S.shared.tab === 'now') loadNowPlaying(false);
      loadUpdate();
    }, 6000);
    const q = $('#q');
    if (q) q.focus();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
