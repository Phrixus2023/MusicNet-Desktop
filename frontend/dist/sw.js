/* MusicNet Desktop PWA Service Worker
 * 本地 Go 服务始终负责提供界面资源，因此这里不缓存页面，避免升级后
 * 浏览器继续使用旧版前端；保留 fetch 监听用于满足 PWA 安装条件。 */
self.addEventListener('install', () => {
  self.skipWaiting();
});

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', (event) => {
  // 不调用 respondWith：直接走浏览器默认网络请求，不干涉鉴权 Cookie、
  // SSE（/api/browser/presence）和音频 Range 请求。
});