import { describe, expect, it } from 'vitest'

import { clampView, initialView, minScale, rotate, rotateAt, zoomAt } from './geometry'

describe('редактор аватара: геометрия', () => {
  it('начальный вид закрывает круг по короткой стороне', () => {
    expect(initialView(1000, 500, 100)).toEqual({ x: 0, y: 0, scale: 0.4, angle: 0 })
    expect(minScale(500, 1000, 100)).toBe(0.4)
  })

  it('не даёт уменьшить картинку так, что круг станет пустым', () => {
    expect(clampView({ x: 0, y: 0, scale: 0.1, angle: 0 }, 1000, 500, 100).scale).toBe(0.4)
  })

  it('сдвиг ограничен краем картинки', () => {
    // При scale 0.4 картинка 400×200: по x можно уйти на 100, по y — никуда
    const v = clampView({ x: 500, y: 50, scale: 0.4, angle: 0 }, 1000, 500, 100)
    expect(v.x).toBeCloseTo(100)
    expect(v.y).toBeCloseTo(0)
  })

  it('после поворота на 90° длинная сторона идёт по вертикали', () => {
    const v = clampView({ x: 500, y: 500, scale: 0.4, angle: 90 }, 1000, 500, 100)
    expect(v.x).toBeCloseTo(0)
    expect(v.y).toBeCloseTo(100)
  })

  it('увеличение и поворот держат точку под пальцем на месте', () => {
    const z = zoomAt({ x: 10, y: 0, scale: 1, angle: 0 }, 2, 50, 0)
    expect(z).toEqual({ x: -30, y: 0, scale: 2, angle: 0 })
    const r = rotateAt({ x: 0, y: 0, scale: 1, angle: 0 }, 90, 10, 0)
    expect(r.angle).toBe(90)
    expect(r.x).toBeCloseTo(10)
    expect(r.y).toBeCloseTo(-10)
    expect(rotate(1, 0, 90).y).toBeCloseTo(1)
  })
})
