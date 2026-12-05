import { describe, expect, it, vi } from 'vitest'

import { installKeyboardScrollFix } from './keyboard-scroll'

/** Окно с управляемой видимой областью: height меньше innerHeight — открыта клавиатура. */
const setup = () => {
  const vv = Object.assign(new EventTarget(), { height: 800 })
  const doc = new EventTarget()
  let scrollY = 0
  const scrollTo = vi.fn((_x: number, y: number) => {
    scrollY = y
  })
  const win = {
    document: doc,
    innerHeight: 800,
    visualViewport: vv,
    get scrollY() {
      return scrollY
    },
    scrollTo,
    setTimeout: (fn: () => void) => (fn(), 0),
  } as unknown as Window
  const stop = installKeyboardScrollFix(win)
  // Фокус на «элементе»: matches отвечает, поле ли это для текста
  const focus = (isField: boolean) => {
    const target = Object.assign(new EventTarget(), { matches: () => isField })
    const event = new Event('focusin')
    Object.defineProperty(event, 'target', { value: target })
    doc.dispatchEvent(event)
  }
  return { vv, scrollTo, stop, focus, scroll: (y: number) => (scrollY = y) }
}

describe('клавиатура телефона: страница возвращается на место', () => {
  it('после скрытия клавиатуры прокрутка — как до фокуса', () => {
    const { vv, scrollTo, stop, focus, scroll } = setup()
    scroll(120)
    focus(true)
    vv.height = 450
    scroll(400) // браузер подвинул страницу к полю
    vv.dispatchEvent(new Event('resize'))
    expect(scrollTo).not.toHaveBeenCalled()
    vv.height = 800
    vv.dispatchEvent(new Event('resize'))
    expect(scrollTo).toHaveBeenCalledWith(0, 120)
    stop()
  })

  it('кнопки и чекбоксы клавиатуру не открывают — их не трогаем', () => {
    const { vv, scrollTo, stop, focus, scroll } = setup()
    focus(false)
    scroll(300)
    vv.dispatchEvent(new Event('resize'))
    expect(scrollTo).not.toHaveBeenCalled()
    stop()
  })
})
