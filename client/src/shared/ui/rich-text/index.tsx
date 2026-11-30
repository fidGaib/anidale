import { Fragment, useMemo } from 'react'
import { Link } from 'react-router-dom'

import { splitMarks } from './marks'

export { insertMention, mentionAt, normalizeTag, parseMarks, splitMarks } from './marks'

/** Упоминание из ответа сервера: логин, как написан в тексте, и кто это. */
export interface MentionLink {
  login: string
  user: { id: number }
}

/** Упоминание, как оно приходит в ответе GraphQL (все поля nullable). */
export interface RawMention {
  login?: string | null
  user?: { id?: number | null } | null
}

/** Упоминания из ответа: без логина или человека — пропускаются. */
export const toMentions = (list?: (RawMention | null)[] | null): MentionLink[] =>
  (list ?? []).flatMap((m) => (m?.login && m.user?.id ? [{ login: m.login, user: { id: m.user.id } }] : []))

export const tagHref = (tag: string) => `/tag/${encodeURIComponent(tag)}`

/**
 * Текст с кликабельными ссылками. Остальное выводится как обычный текст (React экранирует его сам).
 * mentions — упоминания записи или комментария: только эти @логины становятся ссылками на профиль.
 * hashtags — #теги ведут на ленту по тегу. Без этих свойств текст размечается как раньше (только ссылки).
 */
export const RichText = ({
  text,
  mentions,
  hashtags = false,
}: {
  text: string
  mentions?: MentionLink[] | null
  hashtags?: boolean
}) => {
  const people = useMemo(() => {
    if (!mentions) return null
    return new Map(mentions.map((m) => [m.login.toLowerCase(), m.user.id]))
  }, [mentions])
  const parts = useMemo(
    () => splitMarks(text, { mentions: people ? new Set(people.keys()) : undefined, hashtags }),
    [text, people, hashtags],
  )

  return (
    <>
      {parts.map((part, index) => {
        switch (part.kind) {
          case 'text':
            return <Fragment key={index}>{part.text}</Fragment>
          case 'link':
            return (
              <a key={index} href={part.url} target='_blank' rel='noopener noreferrer nofollow'>
                {part.text}
              </a>
            )
          case 'mention':
            return (
              <Link key={index} to={`/profile/${people?.get(part.login) ?? 0}`} data-mention={part.login}>
                {part.text}
              </Link>
            )
          case 'tag':
            return (
              <Link key={index} to={tagHref(part.tag)} data-hashtag={part.tag}>
                {part.text}
              </Link>
            )
        }
      })}
    </>
  )
}
