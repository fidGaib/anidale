import { describe, expect, it } from 'vitest'

import { WALLPAPERS, effectiveWall } from './wallpaper'

describe('обои чата', () => {
  it('по умолчанию — обычный фон, узор остаётся в выборе', () => {
    expect(WALLPAPERS[0].id).toBe('plain')
    expect(WALLPAPERS.some((w) => w.id === 'doodles')).toBe(true)
  })

  it('своя картинка пропала — обычный фон', () => {
    expect(effectiveWall('custom', '')).toBe('plain')
    expect(effectiveWall('custom', 'data:image/jpeg;base64,x')).toBe('custom')
    expect(effectiveWall('ocean', '')).toBe('ocean')
  })
})
