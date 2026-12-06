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
