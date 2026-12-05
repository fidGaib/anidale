import { describe, expect, it } from 'vitest'

import { ClientError, createErrorReporter, isNoise } from './error-reporter'

const err = (message: string, stack = `Error: ${message}\n    at f (index.js:1:1)`): ClientError => ({
  message,
  stack,
  url: 'https://anidale.ru/feed',
})

describe('error-reporter: какие ошибки уходят на сервер', () => {
  it('одна и та же ошибка — один раз', () => {
    const sent: ClientError[] = []
    const report = createErrorReporter((e) => sent.push(e))
    report(err('boom'))
    report(err('boom'))
    report(err('other'))
    expect(sent.map((e) => e.message)).toEqual(['boom', 'other'])
  })

  it('не больше лимита за загрузку страницы', () => {
    const sent: ClientError[] = []
    const report = createErrorReporter((e) => sent.push(e), 3)
    for (let i = 0; i < 10; i++) report(err(`e${i}`))
    expect(sent).toHaveLength(3)
  })

  it('шум не отправляется', () => {
    expect(isNoise(err('Script error.'))).toBe(true)
    expect(isNoise(err('ResizeObserver loop completed with undelivered notifications.'))).toBe(true)
    expect(isNoise(err('x', 'at chrome-extension://abc/content.js:1:1'))).toBe(true)
    expect(isNoise(err("TypeError: Cannot read properties of undefined (reading 'id')"))).toBe(false)
  })
})
