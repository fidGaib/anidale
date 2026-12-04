import { afterEach, describe, expect, it } from 'vitest'

import { imageSrcSet, imageUrl, setAvifSupport, thumbUrl } from './image-source'

afterEach(() => setAvifSupport(false))

describe('адреса картинок', () => {
  it('без AVIF отдаёт webp, с ним — avif', () => {
    expect(imageUrl('posts/ab/abcd')).toMatch(/\/storage\/posts\/ab\/abcd\.webp$/)
    setAvifSupport(true)
    expect(imageUrl('posts/ab/abcd')).toMatch(/\/storage\/posts\/ab\/abcd\.avif$/)
  })

  it('вариант по ширине получает суффикс, пустой путь — пустую строку', () => {
    expect(imageUrl('avatars/ab/abcd', 480)).toMatch(/abcd-480\.webp$/)
    expect(imageUrl('')).toBe('')
    expect(imageUrl(null, 960)).toBe('')
  })

  it('srcset перечисляет телефон, планшет и полный размер', () => {
    const set = imageSrcSet('posts/ab/abcd')
    expect(set).toMatch(/abcd-480\.webp 480w, .*abcd-960\.webp 960w, .*abcd\.webp 1920w$/)
    expect(imageSrcSet(undefined)).toBe('')
  })

  it('превью берёт квадрат small, а без него — уменьшенный medium', () => {
    expect(thumbUrl('posts/aa/small', 'posts/bb/medium')).toMatch(/small\.webp$/)
    expect(thumbUrl('', 'posts/bb/medium')).toMatch(/medium-480\.webp$/)
  })
})

describe('внешние ссылки источника', () => {
  it('imageUrl возвращает ссылку как есть, без вариантов ширины', () => {
    const url = 'https://s4.anilist.co/file/anilistcdn/media/anime/cover/large/1.png'
    expect(imageUrl(url)).toBe(url)
    expect(imageUrl(url, 480)).toBe(url)
  })

  it('srcset для внешней ссылки пуст — браузер возьмёт src', () => {
    expect(imageSrcSet('https://example.com/a.png')).toBe('')
  })
})
