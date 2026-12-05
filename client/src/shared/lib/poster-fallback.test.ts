import { describe, expect, it } from 'vitest'

import { isExternalPoster } from './poster-fallback'

describe('isExternalPoster: чьи картинки заменяются заглушкой', () => {
  it('постеры Shikimori на старом и новом домене и AniList', () => {
    expect(isExternalPoster('https://shikimori.one/system/animes/original/1.jpg')).toBe(true)
    expect(isExternalPoster('https://shikimori.io/uploads/poster/animes/1/a.jpeg')).toBe(true)
    expect(isExternalPoster('https://s4.anilist.co/file/anilistcdn/media/anime/cover/large/x.jpg')).toBe(true)
  })

  it('свои картинки не трогает', () => {
    expect(isExternalPoster('https://anidale.ru/storage/posts/a.webp')).toBe(false)
    expect(isExternalPoster('/storage/anime/a.webp')).toBe(false)
    expect(isExternalPoster('https://evil.com/shikimori.io/a.jpg')).toBe(false)
  })
})
