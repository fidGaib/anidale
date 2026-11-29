/** Подписи для списка активных сеансов (отдельно от компонентов — так их проще проверить тестом). */

const time = (date: Date) => date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

const startOfDay = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()

/** «12 мая в 14:07» (с годом, если он не текущий); «сегодня в …», «вчера в …». */
export const formatMoment = (timestamp: number, now = Date.now()) => {
  if (!timestamp) return 'неизвестно'
  const date = new Date(timestamp)
  const today = new Date(now)
  const days = Math.round((startOfDay(today) - startOfDay(date)) / 86_400_000)
  if (days === 0) return `сегодня в ${time(date)}`
  if (days === 1) return `вчера в ${time(date)}`
  const day = date.toLocaleDateString('ru-RU', {
    day: 'numeric',
    month: 'long',
    ...(date.getFullYear() !== today.getFullYear() ? { year: 'numeric' } : {}),
  })
  return `${day} в ${time(date)}`
}

/**
 * Последняя активность. Сервер обновляет её раз в несколько минут, поэтому «сейчас» — последние 10 минут.
 */
export const formatActivity = (timestamp: number, now = Date.now()) => {
  if (!timestamp) return 'неизвестно'
  const minutes = Math.floor((now - timestamp) / 60_000)
  if (minutes < 10) return 'сейчас'
  if (minutes < 60) return `${minutes} мин. назад`
  return formatMoment(timestamp, now)
}

/** «Chrome 120, Windows». */
export const sessionTitle = (session: { browser: string; os: string }) =>
  [session.browser, session.os].filter(Boolean).join(', ')

/** «6 декабря» — день, когда аккаунт сотрётся окончательно. */
export const formatDeletionDay = (timestamp: number) =>
  new Date(timestamp).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })
