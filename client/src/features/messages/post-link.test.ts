import { describe, expect, it } from 'vitest'

import { attachmentsSummary, findPostLink, pluralRu, shortAgo } from './post-link'

describe('findPostLink', () => {
  it('узнаёт ссылку на пост, отправленную из «Поделиться»', () => {
    expect(findPostLink('https://anidale.ru/feed?post=42')).toEqual({ postId: 42, only: true })
    expect(findPostLink('http://www.anidale.ru/feed?post=7&x=1')).toEqual({ postId: 7, only: true })
  })

  it('ссылка внутри текста — карточка вместе с текстом', () => {
    expect(findPostLink('глянь https://anidale.ru/feed?post=5 ахах')).toEqual({ postId: 5, only: false })
  })

  it('не трогает чужие сайты и обычный текст', () => {
    expect(findPostLink('https://evil.example/feed?post=5')).toBeNull()
    expect(findPostLink('просто текст')).toBeNull()
    expect(findPostLink('https://anidale.ru/feed?post=0')).toBeNull()
  })
})

describe('shortAgo', () => {
  const now = new Date('2026-12-06T22:00:00').getTime()
  it('коротко: минуты, часы, дни', () => {
    expect(shortAgo(now - 5 * 60_000, now)).toBe('5 мин')
    expect(shortAgo(now - 13 * 3600_000, now)).toBe('13ч')
    expect(shortAgo(now - 3 * 86400_000, now)).toBe('3 дн')
  })
})

describe('вложения в карточке', () => {
  it('склоняет по числу', () => {
    expect(pluralRu(1, 'голос', 'голоса', 'голосов')).toBe('голос')
    expect(pluralRu(3, 'голос', 'голоса', 'голосов')).toBe('голоса')
    expect(pluralRu(11, 'голос', 'голоса', 'голосов')).toBe('голосов')
    expect(pluralRu(22, 'голос', 'голоса', 'голосов')).toBe('голоса')
  })

  it('считает, что осталось за «Ещё»', () => {
    expect(attachmentsSummary(0, 5, 3)).toBe('2 трека')
    expect(attachmentsSummary(4, 2, 3)).toBe('1 видео и 2 трека')
    expect(attachmentsSummary(1, 6, 3)).toBe('4 трека')
  })
})
