import { describe, expect, it, vi } from 'vitest'

import { fetchWithProgress, isDisplayable, originalLabel, resolutionLabel, toOriginal } from './original-image'

describe('resolutionLabel', () => {
  it('называет 8K, 4K и 2K по длинной стороне, остальное — числами', () => {
    expect(resolutionLabel(7680, 4320)).toBe('8K')
    expect(resolutionLabel(2160, 3840)).toBe('4K')
    expect(resolutionLabel(2560, 1440)).toBe('2K')
    expect(resolutionLabel(1600, 900)).toBe('1600×900')
    expect(resolutionLabel(0, 0)).toBe('')
  })
})

describe('toOriginal и originalLabel', () => {
  it('сжатая картинка оригинала не имеет', () => {
    expect(toOriginal({ original: '', width: 100, height: 100 })).toBeUndefined()
    expect(toOriginal(null)).toBeUndefined()
  })

  it('подпись — разрешение и вес', () => {
    const original = toOriginal({
      original: 'posts/ab/abc-orig.png',
      originalSize: 3 * 1024 * 1024,
      width: 3840,
      height: 2160,
    })
    expect(original?.src).toContain('/storage/posts/ab/abc-orig.png')
    expect(original && originalLabel(original)).toBe('4K · 3.0 МБ')
  })
})

describe('isDisplayable', () => {
  it('браузерные форматы показываются, tiff — только скачивается', () => {
    expect(isDisplayable('/storage/a-orig.jpg')).toBe(true)
    expect(isDisplayable('/storage/a-orig.PNG')).toBe(true)
    expect(isDisplayable('/storage/a-orig.tif')).toBe(false)
  })
})

describe('fetchWithProgress', () => {
  it('сообщает долю загруженного и собирает файл', async () => {
    const chunks = [new Uint8Array([1, 2]), new Uint8Array([3, 4])]
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        chunks.forEach((c) => controller.enqueue(c))
        controller.close()
      },
    })
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(new Response(body, { headers: { 'Content-Length': '4', 'Content-Type': 'image/png' } })),
    )
    const parts: number[] = []
    const blob = await fetchWithProgress('/storage/x.png', (p) => parts.push(p))
    expect(parts).toEqual([0.5, 1, 1])
    expect(blob.size).toBe(4)
    expect(blob.type).toBe('image/png')
    vi.unstubAllGlobals()
  })

  it('ошибка сервера — исключение', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('', { status: 403 })))
    await expect(fetchWithProgress('/storage/x.png', () => undefined)).rejects.toThrow('403')
    vi.unstubAllGlobals()
  })
})
