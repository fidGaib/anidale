import { toTimestamp } from '@/shared/lib/time'
import { MentionLink, RawMention, toMentions } from '@/shared/ui/rich-text'

/** Автор или адресат комментария. */
export interface CommentUser {
  id: number
  login: string
  avatar: string
}

/**
 * Комментарий под записью. Один уровень вложенности — все ответы
 * лежат под корневым комментарием (rootId), replyTo — кому ответили («имя → имя»).
 */
export interface CommentItem {
  id: number
  text: string
  date: number
  postId: number
  /** null у удалённого корня: его ответы остаются под «Комментарий удалён» */
  user: CommentUser | null
  rootId: number | null
  parentId: number | null
  replyTo: CommentUser | null
  editedAt: number | null
  deleted: boolean
  repliesCount: number
  /** Загруженные ответы ветки, старые первыми */
  replies: CommentItem[]
  /** Кто упомянут в тексте (@логин) */
  mentions: MentionLink[]
}

type RawUser = { id?: number | null; login?: string | null; avatar?: string | null } | null | undefined

export interface RawComment {
  id?: number | null
  text?: string | null
  date?: unknown
  postId?: number | null
  rootId?: number | null
  parentId?: number | null
  editedAt?: unknown
  deleted?: boolean | null
  repliesCount?: number | null
  user?: RawUser
  replyTo?: RawUser
  replies?: RawComment[] | null
  mentions?: RawMention[] | null
}

const toUser = (u: RawUser): CommentUser | null =>
  u ? { id: u.id ?? 0, login: u.login ?? '', avatar: u.avatar ?? '' } : null

export const toComment = (c: RawComment): CommentItem => ({
  id: c.id ?? 0,
  text: c.text ?? '',
  date: toTimestamp(c.date),
  postId: c.postId ?? 0,
  user: toUser(c.user),
  rootId: c.rootId ?? null,
  parentId: c.parentId ?? null,
  replyTo: toUser(c.replyTo),
  editedAt: c.editedAt ? toTimestamp(c.editedAt) : null,
  deleted: !!c.deleted,
  repliesCount: c.repliesCount ?? 0,
  replies: (c.replies ?? []).map(toComment),
  mentions: toMentions(c.mentions),
})

const byId = (a: CommentItem, b: CommentItem) => a.id - b.id

/** Добавить ответы в ветку без повторов, по порядку. */
export const mergeReplies = (current: CommentItem[], fetched: CommentItem[]) => {
  const ids = new Set(current.map((c) => c.id))
  return [...current, ...fetched.filter((c) => !ids.has(c.id))].sort(byId)
}

/** Новый комментарий: корневой — наверх, ответ — в конец своей ветки (счётчик растёт). */
export const addComment = (list: CommentItem[], item: CommentItem): CommentItem[] => {
  if (item.rootId == null) return list.some((c) => c.id === item.id) ? list : [item, ...list]
  return list.map((root) => {
    if (root.id !== item.rootId || root.replies.some((r) => r.id === item.id)) return root
    return { ...root, repliesCount: root.repliesCount + 1, replies: mergeReplies(root.replies, [item]) }
  })
}

/** Правка: текст и пометка «изменено», ответы ветки не трогаются. */
export const replaceComment = (list: CommentItem[], item: CommentItem): CommentItem[] =>
  list.map((root) => {
    if (root.id === item.id) return { ...root, text: item.text, editedAt: item.editedAt }
    if (root.id !== item.rootId) return root
    return { ...root, replies: root.replies.map((r) => (r.id === item.id ? { ...item, replies: [] } : r)) }
  })

/**
 * Удаление. Корень с ответами становится «Комментарий удалён» (soft), без ответов — исчезает.
 * Ушёл последний ответ удалённого корня — исчезает и корень. soft приходит с сервера (сокет);
 * без него решает число ответов ветки.
 */
export const removeComment = (list: CommentItem[], id: number, soft?: boolean): CommentItem[] =>
  list.flatMap((root) => {
    if (root.id === id) {
      return soft ?? root.repliesCount > 0 ? [{ ...root, deleted: true, text: '', user: null }] : []
    }
    if (!root.replies.some((r) => r.id === id)) return [root]
    const next = {
      ...root,
      repliesCount: Math.max(root.repliesCount - 1, 0),
      replies: root.replies.filter((r) => r.id !== id),
    }
    return next.deleted && next.repliesCount === 0 ? [] : [next]
  })

/** Подгруженная страница ответов ветки; last — последняя страница, тогда счётчик сверяется с фактом. */
export const withReplies = (root: CommentItem, fetched: CommentItem[], last: boolean): CommentItem => {
  const replies = mergeReplies(root.replies, fetched)
  return { ...root, replies, repliesCount: last ? replies.length : Math.max(root.repliesCount, replies.length) }
}

/** «1 ответ», «3 ответа», «5 ответов». */
export const repliesLabel = (n: number) => {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return `${n} ответ`
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} ответа`
  return `${n} ответов`
}
