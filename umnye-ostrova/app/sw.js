const SW_VER = 'umnye-ostrova-v9';
const ASSETS = [
  'index.html', 'app.css', 'engine.js', 'templates.js', 'packs.js', 'topics.js', 'courses.js',
  'scenes.js',
  'manifest.json',
  'icons/icon-192.png', 'icons/icon-512.png',
  'icons/icon-maskable-192.png', 'icons/icon-maskable-512.png'
];

self.addEventListener('install', e => {
  e.waitUntil(caches.open(SW_VER).then(c => c.addAll(ASSETS)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', e => {
  e.waitUntil(
    caches.keys().then(keys => Promise.all(keys.filter(k => k !== SW_VER).map(k => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', e => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET') return;
  // App shell: cache-first, refresh in background; navigations fall back to index.html
  if (e.request.mode === 'navigate') {
    e.respondWith(
      fetch(e.request).then(r => {
        const copy = r.clone();
        caches.open(SW_VER).then(c => c.put('index.html', copy));
        return r;
      }).catch(() => caches.match('index.html'))
    );
    return;
  }
  if (url.origin === location.origin) {
    e.respondWith(
      caches.match(e.request).then(hit => {
        const net = fetch(e.request).then(r => {
          if (r.ok) {
            const copy = r.clone();
            caches.open(SW_VER).then(c => c.put(e.request, copy));
          }
          return r;
        }).catch(() => hit);
        return hit || net;
      })
    );
  }
});
