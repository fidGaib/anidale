import { describe, expect, it } from 'vitest'

import { base64UrlToBytes } from './web-push'

describe('base64UrlToBytes', () => {
  it('декодирует base64url без выравнивания', () => {
    expect(Array.from(base64UrlToBytes('-_8'))).toEqual([0xfb, 0xff])
    expect(Array.from(base64UrlToBytes('AQID'))).toEqual([1, 2, 3])
    expect(Array.from(base64UrlToBytes('AQ'))).toEqual([1])
  })

  it('ключ VAPID — 65 байт', () => {
    const key = 'B' + 'A'.repeat(86)
    expect(base64UrlToBytes(key)).toHaveLength(65)
  })
})
