import { describe, expect, it } from 'vitest'

import { lengthHint, REVIEW_MAX, scoreTone, wasEdited } from './model'

describe('рецензии', () => {
  it('подсказка длины', () => {
    expect(lengthHint(40)).toBe('Ещё 60 симв. до минимума')
    expect(lengthHint(100)).toBe(`100 / ${REVIEW_MAX}`)
    expect(lengthHint(REVIEW_MAX + 5)).toBe('Длиннее на 5 симв.')
  })

  it('тон оценки', () => {
    expect(scoreTone(10)).toBe('good')
    expect(scoreTone(8)).toBe('good')
    expect(scoreTone(7)).toBe('mixed')
    expect(scoreTone(5)).toBe('mixed')
    expect(scoreTone(4)).toBe('bad')
  })

  it('отметка «изменено»', () => {
    expect(wasEdited(0, 30_000)).toBe(false)
    expect(wasEdited(0, 120_000)).toBe(true)
  })
})
