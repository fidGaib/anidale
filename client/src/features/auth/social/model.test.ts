import { describe, expect, it } from 'vitest'

import { parseTelegramHash, telegramStartUrl, vkStartUrl } from './model'

describe('social login', () => {
  it('разбирает tgAuthResult с кириллицей', () => {
    const json = JSON.stringify({ id: 1, first_name: 'Аня', hash: 'x' })
    const b64 = btoa(String.fromCharCode(...new TextEncoder().encode(json)))
    expect(parseTelegramHash('#tgAuthResult=' + b64)).toBe(json)
    expect(parseTelegramHash('#foo=1')).toBeNull()
    expect(parseTelegramHash('#tgAuthResult=%%%')).toBeNull()
  })
  it('строит адреса входа', () => {
    expect(vkStartUrl('link', true)).toContain('/api/auth/vk/start?mode=link&consent=1')
    const tg = new URL(telegramStartUrl('123', 'https://anidale.ru'))
    expect(tg.searchParams.get('bot_id')).toBe('123')
    expect(tg.searchParams.get('return_to')).toBe('https://anidale.ru/auth/telegram')
  })
})
