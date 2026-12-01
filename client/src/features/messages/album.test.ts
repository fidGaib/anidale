import { describe, expect, it } from 'vitest'

import { albumSpan, albumTileStyle } from './helpers'

// Ширины плиток по рядам: в каждом ряду сумма — 6 колонок
const rows = (count: number) => Array.from({ length: count }, (_, i) => albumSpan(count, i))

describe('альбом фото плиткой', () => {
  it('раскладывает по количеству, как в Telegram', () => {
    expect(rows(1)).toEqual([6])
    expect(rows(2)).toEqual([3, 3])
    expect(rows(3)).toEqual([6, 3, 3])
    expect(rows(4)).toEqual([3, 3, 3, 3])
    expect(rows(5)).toEqual([3, 3, 2, 2, 2])
    expect(rows(6)).toEqual([2, 2, 2, 2, 2, 2])
    expect(rows(7)).toEqual([6, 2, 2, 2, 2, 2, 2])
  })

  it('каждый ряд ровно заполнен', () => {
    for (let n = 1; n <= 10; n++) {
      const total = rows(n).reduce((a, b) => a + b, 0)
      expect(total % 6).toBe(0)
    }
  })

  it('одно фото держит свои пропорции в разумных пределах', () => {
    expect(albumTileStyle(1, 0, 1600, 900).aspectRatio).toBe(String(1600 / 900))
    expect(albumTileStyle(1, 0, 100, 1000).aspectRatio).toBe('0.6')
    expect(albumTileStyle(1, 0).aspectRatio).toBe('1')
  })
})
