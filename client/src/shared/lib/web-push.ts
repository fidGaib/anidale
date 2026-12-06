/**
 * Уведомления в браузере (Web Push) и service worker сайта (public/sw.js).
 * Сервер шлёт push по подписке браузера; ключ VAPID отдаёт запрос webPushKey.
 */

/** Ключ VAPID (base64url) → байты для pushManager.subscribe. */
export const base64UrlToBytes = (value: string): Uint8Array => {
  const base64 = value.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
  const raw = atob(padded)
  const bytes = new Uint8Array(new ArrayBuffer(raw.length))
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
  return bytes
}

/** Браузер умеет push: service worker, PushManager и уведомления (на iOS — только у сайта, добавленного на экран «Домой»). */
export const webPushSupported = () =>
  typeof window !== 'undefined' &&
  'serviceWorker' in navigator &&
  'PushManager' in window &&
  'Notification' in window

/** Регистрирует service worker в собранной версии сайта; в разработке он мешал бы горячей перезагрузке. */
export const registerServiceWorker = () => {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch((e: unknown) => console.warn('service worker:', e))
  })
}

const registration = async () => {
  // В разработке service worker не регистрируется автоматически — для проверки push регистрируем здесь
  const existing = await navigator.serviceWorker.getRegistration('/')
  if (!existing) await navigator.serviceWorker.register('/sw.js')
  return navigator.serviceWorker.ready
}

/** Текущая подписка этого браузера или null. */
export const currentSubscription = async (): Promise<PushSubscription | null> => {
  if (!webPushSupported()) return null
  const reg = await navigator.serviceWorker.getRegistration('/')
  return (await reg?.pushManager.getSubscription()) ?? null
}

/** Спрашивает разрешение и подписывает браузер. Возвращает подписку в JSON для сервера. */
export const subscribeWebPush = async (vapidKey: string): Promise<string> => {
  const permission = await Notification.requestPermission()
  if (permission !== 'granted') throw new Error('Браузер не разрешил уведомления. Разрешите их в настройках сайта.')
  const reg = await registration()
  const old = await reg.pushManager.getSubscription()
  const key = base64UrlToBytes(vapidKey)
  // Подписка со старым ключом сервера не работает — пересоздаём
  if (old && !sameKey(old.options.applicationServerKey, key)) await old.unsubscribe()
  const sub =
    (old && sameKey(old.options.applicationServerKey, key) ? old : null) ??
    (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key }))
  return JSON.stringify(sub)
}

/** Отписывает браузер; возвращает JSON бывшей подписки, чтобы сервер её забыл. */
export const unsubscribeWebPush = async (): Promise<string | null> => {
  const sub = await currentSubscription()
  if (!sub) return null
  const json = JSON.stringify(sub)
  await sub.unsubscribe()
  return json
}

const sameKey = (a: ArrayBuffer | null | undefined, b: Uint8Array) => {
  if (!a) return false
  const x = new Uint8Array(a)
  return x.length === b.length && x.every((v, i) => v === b[i])
}
