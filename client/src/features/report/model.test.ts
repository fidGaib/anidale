import { describe, expect, it } from 'vitest'

import { BAN_TERMS, REPORT_REASONS, reasonTitle } from './model'

describe('report model', () => {
  it('подписывает известные причины и оставляет неизвестные как есть', () => {
    expect(reasonTitle('spam')).toBe('Спам')
    expect(reasonTitle('weird')).toBe('weird')
  })
  it('причины совпадают с серверными', () => {
    expect(REPORT_REASONS.map((r) => r.key)).toEqual(['spam', 'abuse', 'adult', 'violence', 'other'])
  })
  it('есть бессрочная блокировка', () => {
    expect(BAN_TERMS.some((t) => t.days === 0)).toBe(true)
  })
})
