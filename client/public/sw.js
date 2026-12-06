/* global self, caches, fetch, URL */
/* Service worker AniDale: уведомления в браузере, кэш статики и страница «нет сети».
 * Запросы к API (/graphql, /api, /ws) и файлам пользователей не кэшируются. */
const VERSION = 'v2'
const STATIC = `anidale-static-${VERSION}`
const OFFLINE = '/offline.html'

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(STATIC)
      .then((cache) => cache.addAll([OFFLINE, '/icon-192.png']))
      .then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k.startsWith('anidale-') && k !== STATIC).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  if (req.method !== 'GET') return
  const url = new URL(req.url)
  if (url.origin !== self.location.origin) return

  // Собранные файлы с хешем в имени не меняются — сначала кэш
  if (url.pathname.startsWith('/assets/')) {
    event.respondWith(
      caches.open(STATIC).then(async (cache) => {
        const hit = await cache.match(req)
        if (hit) return hit
        const res = await fetch(req)
        if (res.ok) cache.put(req, res.clone())
        return res
      }),
    )
    return
  }

  // Сервер и вход через соцсети (переадресации на чужие сайты) — браузер сам, без service worker
  if (/^\/(api|graphql|ws|auth|storage)(\/|$)/.test(url.pathname)) return

  // Страницы — из сети; заглушка, только если сети действительно нет
  if (req.mode === 'navigate') {
    event.respondWith(
      fetch(req).catch(async (err) => {
        if (self.navigator.onLine === false) {
          const page = await caches.match(OFFLINE)
          if (page) return page
        }
        throw err
      }),
    )
  }
})

self.addEventListener('push', (event) => {
  let data = {}
  try {
    data = event.data ? event.data.json() : {}
  } catch {
    data = { body: event.data ? event.data.text() : '' }
  }
  const title = data.title || 'AniDale'
  event.waitUntil(
    self.registration.showNotification(title, {
      body: data.body || '',
      tag: data.tag || undefined,
      icon: '/icon-192.png',
      badge: '/icon-192.png',
      data: { url: data.url || '/feed' },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const target = new URL(event.notification.data?.url || '/feed', self.location.origin)
  // Только свой сайт
  if (target.origin !== self.location.origin) return
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      const tab = list.find((c) => new URL(c.url).origin === self.location.origin)
      if (tab) {
        return tab.focus().then((c) => (c && 'navigate' in c ? c.navigate(target.href) : undefined))
      }
      return self.clients.openWindow(target.href)
    }),
  )
})
