import { describe, expect, it } from 'vitest'

import { qrDataUrl } from './totp'

describe('qrDataUrl', () => {
  it('рисует SVG QR-кода для otpauth-ссылки', () => {
    const url = qrDataUrl('otpauth://totp/AniDale:me?secret=ABC&issuer=AniDale')
    expect(url.startsWith('data:image/svg+xml')).toBe(true)
    expect(decodeURIComponent(url)).toContain('<svg')
  })
})
