/**
 * Разбор текста на ссылки, упоминания @логин и хэштеги #тег. Правила совпадают с сервером
 * (server-go/internal/post/marks.go): что сервер сохранил, то здесь и подсветится.
 * - ссылки (http(s)://, www.) разбираются первыми: @ и # внутри адреса — часть адреса;
 * - @ и # считаются, только если перед ними начало текста или не буква/цифра/«_»
 *   (почта a@b.ru и «C#» — не упоминание и не тег);
 * - логин — всё до пробела (бывают и такие: bot#123, Admin[F.I.D.]); знаки в конце («@vasya,»)
 *   могут относиться к предложению, поэтому у упоминания несколько вариантов логина — от целого слова
 *   до слова без знаков в конце; ссылкой становится самый длинный вариант, который сервер признал;
 * - тег — буквы, цифры и «_», хотя бы одна буква, не длиннее MAX_TAG_LENGTH.
 */

export const MAX_TAG_LENGTH = 64

const TOKEN = /(?:https?:\/\/|www\.)[^\s<>"']+|@[^\s<>"'@]+|#[\p{L}\p{N}_]+/giu
// Знаки в конце, которые обычно относятся к предложению, а не к ссылке
const LINK_TRAILING = /[.,;:!?)\]}»]+$/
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

/**
 * Варианты логина упоминания (без @), от длинного к короткому: всё слово, потом без последнего знака,
 * пока в конце не останется буква, цифра или «_». Пусто, если букв и цифр нет совсем («@.»).
 * «Admin[F.I.D.],» → «Admin[F.I.D.],», «Admin[F.I.D.]», «Admin[F.I.D.», «Admin[F.I.D».
 */
export const loginVariants = (body: string): string[] => {
  const out: string[] = []
  let rest = body
  while (rest) {
    if ([...rest].length <= 64) out.push(rest)
    const last = [...rest].pop() ?? ''
    if (WORD.test(last)) return out
    rest = rest.slice(0, rest.length - last.length)
  }
  return []
}

type Token =
  | { kind: 'link'; start: number; text: string; url: string }
  | { kind: 'mention'; start: number; variants: string[] }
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
      const variants = loginVariants(token.slice(1))
      if (variants.length > 0) yield { kind: 'mention', start, variants }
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
    let part: TextPart
    if (token.kind === 'mention') {
      // Самый длинный вариант, который сервер признал упоминанием; знаки после него — обычный текст
      const login = token.variants.find((v) => opts.mentions?.has(v.toLowerCase()))
      if (!login) continue
      part = { kind: 'mention', login: login.toLowerCase(), text: `@${login}` }
    } else {
      part =
        token.kind === 'link'
          ? { kind: 'link', url: token.url, text: token.text }
          : { kind: 'tag', tag: token.tag, text: token.text }
    }
    if (token.start > last) parts.push({ kind: 'text', text: text.slice(last, token.start) })
    parts.push(part)
    last = token.start + part.text.length
  }
  if (last < text.length) parts.push({ kind: 'text', text: text.slice(last) })
  return parts
}

/** Логины и теги текста — как их находит сервер (без повторов, в нижнем регистре). */
export const parseMarks = (text: string) => {
  const mentions: string[] = []
  const tags: string[] = []
  for (const token of tokens(text, true, true)) {
    if (token.kind === 'mention') {
      // Как Mentions у сервера: самый короткий вариант
      const login = token.variants[token.variants.length - 1].toLowerCase()
      if (!mentions.includes(login)) mentions.push(login)
    }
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
  if (!/^[^\s<>"'@]*$/u.test(query) || [...query].length > 64) return null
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
