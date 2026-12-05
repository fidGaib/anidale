import { describe, expect, it } from 'vitest'

import { GRID_MAX, gridRatio, gridRowSizes, gridRows } from './grid'

describe('gridRowSizes: ряды без пустых мест', () => {
  it('раскладывает по 1–3 в ряду', () => {
    expect(gridRowSizes(1)).toEqual([1])
    expect(gridRowSizes(2)).toEqual([2])
    expect(gridRowSizes(3)).toEqual([1, 2])
    expect(gridRowSizes(4)).toEqual([2, 2])
    expect(gridRowSizes(5)).toEqual([2, 3])
    expect(gridRowSizes(6)).toEqual([3, 3])
    expect(gridRowSizes(7)).toEqual([2, 2, 3])
    expect(gridRowSizes(8)).toEqual([2, 3, 3])
  })

  it('все картинки попадают в ряды, и ни в одном ряду их не больше трёх', () => {
    for (let n = 1; n <= 30; n++) {
      const rows = gridRowSizes(n)
      expect(rows.reduce((a, b) => a + b, 0)).toBe(Math.min(n, GRID_MAX))
      expect(rows.every((size) => size >= 1 && size <= 3)).toBe(true)
      // Одиночный ряд бывает только когда картинок 1 или 3
      if (n !== 1 && n !== 3) expect(rows.every((size) => size >= 2)).toBe(true)
    }
  })
})

describe('gridRows: пропорции ряда', () => {
  it('соотношение ряда — сумма соотношений картинок', () => {
    const rows = gridRows([1, 1.5, 0.75, 1, 1])
    expect(rows.map((r) => r.cells.map((c) => c.index))).toEqual([[0, 1], [2, 3, 4]])
    expect(rows[0].aspect).toBeCloseTo(2.5)
    expect(rows[1].aspect).toBeCloseTo(2.75)
  })

  it('одиночная картинка в ряду — от квадрата до 2:1', () => {
    expect(gridRows([0.6, 1, 1])[0].aspect).toBe(1)
    expect(gridRows([1.8, 1, 1])[0].aspect).toBe(1.8)
  })

  it('без размеров — квадрат, крайние пропорции ограничены', () => {
    expect(gridRatio(null, 100)).toBe(1)
    expect(gridRatio(100, 1000)).toBe(0.6)
    expect(gridRatio(1000, 100)).toBe(1.8)
  })
})
