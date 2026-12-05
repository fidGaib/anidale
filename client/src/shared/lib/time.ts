/**
 * Приводит дату с сервера к миллисекундам. По GraphQL скаляр Date приходит числом,
 * а по сокету (JSON) — строкой ISO, поэтому принимаем оба вида.
 */
export const toTimestamp = (value: unknown): number => {
  if (typeof value === 'number') return value
  if (typeof value === 'string' && value) {
    const numeric = Number(value)
    return Number.isFinite(numeric) ? numeric : Date.parse(value)
  }
  return 0
}

/** «5 мая, 14:07». Пустая строка, если даты нет. */
export const formatDateTime = (timestamp: number) => {
  if (!timestamp) return ''
  return new Date(timestamp).toLocaleString('ru-RU', {
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** Для списка диалогов: сегодня — время, иначе дата. */
export const formatShort = (timestamp: number) => {
  if (!timestamp) return ''
  const date = new Date(timestamp)
  const now = new Date()
  return date.toDateString() === now.toDateString()
    ? date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
    : date.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })
}

export const formatFileSize = (bytes: number) => {
  if (bytes < 1024) return `${bytes} Б`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} КБ`
  if (bytes < 1024 ** 3) return `${(bytes / 1024 / 1024).toFixed(1)} МБ`
  return `${(bytes / 1024 ** 3).toFixed(1)} ГБ`
}

/** Время плеера: «0:07», «12:34», «1:02:03». */
export const formatMediaTime = (seconds: number) => {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00'
  const total = Math.floor(seconds)
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const rest = total % 60
  const pad = (value: number) => String(value).padStart(2, '0')
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(rest)}` : `${minutes}:${pad(rest)}`
}

/** Подпись дня для разделителя в переписке: «Сегодня», «Вчера», «12 мая» (с годом, если он не текущий). */
export const formatDay = (timestamp: number) => {
  if (!timestamp) return ''
  const date = new Date(timestamp)
  const now = new Date()
  const startOf = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  const diffDays = Math.round((startOf(now) - startOf(date)) / 86_400_000)
  if (diffDays === 0) return 'Сегодня'
  if (diffDays === 1) return 'Вчера'
  return date.toLocaleDateString('ru-RU', {
    day: 'numeric',
    month: 'long',
    ...(date.getFullYear() !== now.getFullYear() ? { year: 'numeric' } : {}),
  })
}

/** Ключ календарного дня: сообщения с одним ключом идут под одним разделителем. */
export const dayKey = (timestamp: number) => {
  const d = new Date(timestamp)
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`
}

/**
 * «в сети» или «был(а) 5 мин. назад», «был(а) вчера в 14:07», «был(а) 12 мая».
 * hidden — человек скрыл, когда бывает в сети: всегда «был(а) недавно».
 */
export const formatLastSeen = (online: boolean, lastSeenAt: number, hidden = false) => {
  if (hidden) return 'был(а) недавно'
  if (online) return 'в сети'
  if (!lastSeenAt) return 'был(а) давно'
  const minutes = Math.floor((Date.now() - lastSeenAt) / 60_000)
  if (minutes < 1) return 'был(а) только что'
  if (minutes < 60) return `был(а) ${minutes} мин. назад`
  const date = new Date(lastSeenAt)
  const time = date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
  const day = formatDay(lastSeenAt)
  if (day === 'Сегодня') return `был(а) сегодня в ${time}`
  if (day === 'Вчера') return `был(а) вчера в ${time}`
  return `был(а) ${day}`
}

/** Время записи как во ВКонтакте: «только что», «5 мин назад», «6 ч назад», «вчера в 14:07», «12 мая в 14:07». */
export const formatAgo = (timestamp: number, now = Date.now()) => {
  if (!timestamp) return ''
  const minutes = Math.floor((now - timestamp) / 60_000)
  if (minutes < 1) return 'только что'
  if (minutes < 60) return `${minutes} мин назад`
  if (minutes < 12 * 60) return `${Math.floor(minutes / 60)} ч назад`
  const date = new Date(timestamp)
  const time = date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
  const day = formatDay(timestamp)
  if (day === 'Сегодня') return `сегодня в ${time}`
  if (day === 'Вчера') return `вчера в ${time}`
  return `${day} в ${time}`
}
