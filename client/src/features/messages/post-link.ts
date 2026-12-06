/**
 * Ссылка на пост в тексте сообщения. «Поделиться → в личном сообщении» отправляет постоянную ссылку
 * вида https://anidale.ru/feed?post=123 — по ней чат рисует карточку поста.
 */

/** Наши адреса: текущий сайт и боевой домен (ссылка, отправленная с локальной копии, тоже узнаётся). */
const ownHosts = () => {
  const hosts = new Set(['anidale.ru', 'www.anidale.ru'])
  if (typeof window !== 'undefined' && window.location.host) hosts.add(window.location.host)
  return hosts
}

const POST_URL = /(?:https?:\/\/([^\s/?#]+))?\/feed\?(?:[^\s#]*&)?post=(\d+)[^\s]*/

export interface PostLinkMatch {
  postId: number
  /** В сообщении нет ничего, кроме ссылки: текст не показываем, только карточку. */
  only: boolean
}

/** Находит первую ссылку на наш пост в тексте; null — ссылки нет. */
export const findPostLink = (text: string): PostLinkMatch | null => {
  const match = POST_URL.exec(text)
  if (!match) return null
  const host = match[1]
  if (host && !ownHosts().has(host)) return null
  const postId = Number(match[2])
  if (!Number.isSafeInteger(postId) || postId <= 0) return null
  return { postId, only: match[0] === text.trim() }
}

/** Возраст поста коротко, как в карточках мессенджеров: «5 мин», «13ч», «3 дн», дальше дата. */
export const shortAgo = (timestamp: number, now = Date.now()) => {
  if (!timestamp) return ''
  const minutes = Math.floor((now - timestamp) / 60_000)
  if (minutes < 1) return 'только что'
  if (minutes < 60) return `${minutes} мин`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}ч`
  const days = Math.floor(hours / 24)
  if (days < 7) return `${days} дн`
  return new Date(timestamp).toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })
}

/** Русское склонение по числу: 1 голос, 2 голоса, 5 голосов. */
export const pluralRu = (n: number, one: string, few: string, many: string) => {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return one
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few
  return many
}

/**
 * Что не поместилось в карточку: строки идут сначала видео, потом треки, показаны первые shown.
 * Возвращает «2 видео и 3 трека», «3 трека» и т. п.
 */
export const attachmentsSummary = (videos: number, tracks: number, shown: number) => {
  const hiddenVideos = Math.max(0, videos - shown)
  const hiddenTracks = Math.max(0, tracks - Math.max(0, shown - videos))
  const parts = [
    hiddenVideos > 0 ? `${hiddenVideos} видео` : '',
    hiddenTracks > 0 ? `${hiddenTracks} ${pluralRu(hiddenTracks, 'трек', 'трека', 'треков')}` : '',
  ].filter(Boolean)
  return parts.join(' и ')
}
