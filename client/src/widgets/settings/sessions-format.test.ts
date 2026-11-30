import { describe, expect, it } from 'vitest'

import { formatActivity, formatMoment, sessionTitle } from './sessions-format'

describe('подписи сеансов', () => {
  const now = new Date(2026, 10, 29, 15, 30).getTime()

  it('активность: сейчас, минуты, сегодня, вчера, дата', () => {
    expect(formatActivity(now - 3 * 60_000, now)).toBe('сейчас')
    expect(formatActivity(now - 25 * 60_000, now)).toBe('25 мин. назад')
    expect(formatActivity(new Date(2026, 10, 29, 9, 5).getTime(), now)).toBe('сегодня в 09:05')
    expect(formatActivity(new Date(2026, 10, 28, 23, 0).getTime(), now)).toBe('вчера в 23:00')
    expect(formatActivity(new Date(2026, 4, 12, 14, 7).getTime(), now)).toBe('12 мая в 14:07')
    expect(formatActivity(0, now)).toBe('неизвестно')
  })

  it('дата прошлого года — с годом', () => {
    expect(formatMoment(new Date(2025, 0, 3, 8, 0).getTime(), now)).toMatch(/^3 января 2025.* в 08:00$/)
  })

  it('название сеанса', () => {
    expect(sessionTitle({ browser: 'Chrome 120', os: 'Windows' })).toBe('Chrome 120, Windows')
    expect(sessionTitle({ browser: 'Safari 17', os: '' })).toBe('Safari 17')
  })
})
