/**
 * Разбор текста на ссылки, упоминания @логин и хэштеги #тег. Правила совпадают с сервером
 * (server-go/internal/post/marks.go): что сервер сохранил, то здесь и подсветится.
 * - ссылки (http(s)://, www.) разбираются первыми: @ и # внутри адреса — часть адреса;
 * - @ и # считаются, только если перед ними начало текста или не буква/цифра/«_»
 *   (почта a@b.ru и «C#» — не упоминание и не тег);
 * - логин — буквы, цифры и «_ . - #»; точка, дефис и # в конце относятся к предложению;
 * - тег — буквы, цифры и «_», хотя бы одна буква, не длиннее MAX_TAG_LENGTH.
 */

export const MAX_TAG_LENGTH = 64

const TOKEN = /(?:https?:\/\/|www\.)[^\s<>"']+|@[\p{L}\p{N}_.#-]+|#[\p{L}\p{N}_]+/giu
// Знаки в конце, которые обычно относятся к предложению, а не к ссылке
const LINK_TRAILING = /[.,;:!?)\]}»]+$/
const LOGIN_TRAILING = /[.\-#]+$/
const WORD = /[\p{L}\p{N}_]/u
const ASCII_WORD = /[A-Za-z0-9_]/
const LETTER = /\p{L}/u
const TAG_BODY = /^[\p{L}\p{N}_]+$/u

export type TextPart =
  | { kind: 'text'; text: string }
  | { kind: 'link'; url: string; text: string }
  | { kind: 'mention'; login: string; text: string }
  | { kind: 'tag'; tag: string; text: string }

/** Символ перед позицией index (с учётом суррогатных пар); в начале текста — пробел. */
const charBefore = (text: string, index: number) => {
  if (index === 0) return ' '
  const code = text.charCodeAt(index - 1)
  if (code >= 0xdc00 && code <= 0xdfff && index >= 2) return text.slice(index - 2, index)
  return text[index - 1]
}

/** Тег в том виде, в каком его хранит сервер (без #, в нижнем регистре), или null, если это не тег. */
export const normalizeTag = (raw: string): string | null => {
  const tag = raw.trim().replace(/^#/, '').toLowerCase()
  if (!tag || [...tag].length > MAX_TAG_LENGTH || !TAG_BODY.test(tag) || !LETTER.test(tag)) return null
  return tag
}

type Token =
  | { kind: 'link'; start: number; text: string; url: string }
  | { kind: 'mention'; start: number; text: string; login: string }
  | { kind: 'tag'; start: number; text: string; tag: string }

/**
 * Обходит ссылки, упоминания и теги текста. Без mentions/hashtags соответствующие знаки не разбираются
 * совсем (как раньше: ссылка внутри «@www.site.ru» осталась бы ссылкой).
 */
function* tokens(text: string, mentions: boolean, hashtags: boolean): Generator<Token> {
  const re = new RegExp(TOKEN.source, TOKEN.flags)
  let match: RegExpExecArray | null
  while ((match = re.exec(text)) !== null) {
    const start = match.index
    const token = match[0]
    const prev = charBefore(text, start)
    if (token[0] === '@') {
      if (!mentions || WORD.test(prev)) {
        re.lastIndex = start + 1
        continue
      }
      const shown = token.replace(LOGIN_TRAILING, '')
      if (shown.length > 1) yield { kind: 'mention', start, text: shown, login: shown.slice(1).toLowerCase() }
    } else if (token[0] === '#') {
      if (!hashtags || WORD.test(prev) || prev === '&') {
        re.lastIndex = start + 1
        continue
      }
      const tag = normalizeTag(token)
      if (tag) yield { kind: 'tag', start, text: token, tag }
    } else {
      // Ссылка — только с начала слова, как \b в старом разборе: «xhttps://…» не ссылка
      if (ASCII_WORD.test(prev)) {
        re.lastIndex = start + 1
        continue
      }
      const label = token.replace(LINK_TRAILING, '')
      yield { kind: 'link', start, text: label, url: /^https?:\/\//i.test(label) ? label : `https://${label}` }
    }
  }
}

/**
 * Делит текст на части. mentions — логины (в нижнем регистре), которые сервер признал упоминаниями:
 * только они становятся ссылками, остальные @ остаются текстом. hashtags — выделять ли теги.
 */
export const splitMarks = (text: string, opts: { mentions?: ReadonlySet<string>; hashtags?: boolean } = {}) => {
  const parts: TextPart[] = []
  let last = 0
  for (const token of tokens(text, !!opts.mentions, !!opts.hashtags)) {
    if (token.kind === 'mention' && !opts.mentions?.has(token.login)) continue
    if (token.start > last) parts.push({ kind: 'text', text: text.slice(last, token.start) })
    parts.push(
      token.kind === 'link'
        ? { kind: 'link', url: token.url, text: token.text }
        : token.kind === 'mention'
        ? { kind: 'mention', login: token.login, text: token.text }
        : { kind: 'tag', tag: token.tag, text: token.text },
    )
    last = token.start + token.text.length
  }
  if (last < text.length) parts.push({ kind: 'text', text: text.slice(last) })
  return parts
}

/** Логины и теги текста — как их находит сервер (без повторов, в нижнем регистре). */
export const parseMarks = (text: string) => {
  const mentions: string[] = []
  const tags: string[] = []
  for (const token of tokens(text, true, true)) {
    if (token.kind === 'mention' && !mentions.includes(token.login)) mentions.push(token.login)
    if (token.kind === 'tag' && !tags.includes(token.tag)) tags.push(token.tag)
  }
  return { mentions, tags }
}

/**
 * Набираемое упоминание у курсора: «@sak|» → { start, query: 'sak' }. null — курсор не в упоминании.
 * Пустой query — только что набран @.
 */
export const mentionAt = (text: string, caret: number): { start: number; query: string } | null => {
  const before = text.slice(0, caret)
  const at = before.lastIndexOf('@')
  if (at < 0) return null
  const query = before.slice(at + 1)
  if (!/^[\p{L}\p{N}_.#-]*$/u.test(query) || [...query].length > 64) return null
  if (WORD.test(charBefore(text, at))) return null
  // Внутри ссылки — не упоминание
  const wordStart = Math.max(before.lastIndexOf(' ', at), before.lastIndexOf('\n', at)) + 1
  if (/^(?:https?:\/\/|www\.)/i.test(before.slice(wordStart, at))) return null
  return { start: at, query }
}

/** Подставить выбранный логин вместо набираемого упоминания; курсор — после пробела. */
export const insertMention = (text: string, caret: number, start: number, login: string) => {
  const after = text.slice(caret)
  const value = `${text.slice(0, start)}@${login}${after.startsWith(' ') ? '' : ' '}${after}`
  return { value, caret: start + login.length + 2 }
}
