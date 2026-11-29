// Service worker: offline shell only. Never caches Supabase/API traffic.
const CACHE = 'artex-mobile-v2'
const BASE = new URL('./', self.location).pathname
const SHELL = [BASE, BASE + 'index.html', BASE + 'manifest.webmanifest', BASE + 'icon.svg']

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()))
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  const url = new URL(req.url)
  if (req.method !== 'GET' || url.origin !== self.location.origin) return
  if (!url.pathname.startsWith(BASE)) return
  event.respondWith(
    fetch(req).catch(() => caches.match(req).then((hit) => hit || caches.match(BASE + 'index.html'))),
  )
})
