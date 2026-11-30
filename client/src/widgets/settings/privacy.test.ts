import { describe, expect, it } from 'vitest'

import { formatLastSeen } from '@/shared/lib/time'

import { PRIVACY_ROWS, fromServer, optionLabel } from './privacy-model'

describe('настройки приватности', () => {
  it('у каждой строки есть «все», значения — из схемы сервера', () => {
    const allowed = ['all', 'friends', 'nobody', 'true', 'false']
    for (const row of PRIVACY_ROWS) {
      expect(row.options.length).toBeGreaterThan(1)
      for (const option of row.options) expect(allowed).toContain(option.value)
    }
    // Страницу нельзя скрыть «от всех»: сервер принимает только all | friends
    expect(PRIVACY_ROWS.find((r) => r.key === 'profile')?.options.map((o) => o.value)).toEqual(['all', 'friends'])
  })

  it('подписи значений и перевод ответа сервера', () => {
    expect(optionLabel('messages', 'nobody')).toBe('Никто')
    expect(optionLabel('friends', 'nobody')).toBe('Только я')
    expect(optionLabel('comments', 'нечто')).toBe('')
    const s = fromServer({
      profile: 'friends',
      friends: 'all',
      messages: 'friends',
      comments: 'nobody',
      showOnline: false,
    })
    expect(s).toEqual({
      profile: 'friends',
      friends: 'all',
      messages: 'friends',
      comments: 'nobody',
      showOnline: 'false',
    })
    expect(optionLabel('showOnline', s?.showOnline ?? '')).toBe('Скрывать: «был(а) недавно»')
    expect(fromServer(undefined)).toBeNull()
  })

  it('скрытое «в сети» — «был(а) недавно», даже если человек в сети', () => {
    expect(formatLastSeen(true, 0, true)).toBe('был(а) недавно')
    expect(formatLastSeen(false, Date.now() - 5 * 60_000, true)).toBe('был(а) недавно')
    expect(formatLastSeen(true, 0)).toBe('в сети')
  })
})
