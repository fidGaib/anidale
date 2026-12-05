import { RefObject, useEffect } from 'react'

/**
 * Окно поверх страницы и экранная клавиатура телефона.
 *
 * Когда открывается клавиатура, браузер сдвигает страницу, чтобы поле ввода было видно, а после закрытия
 * клавиатуры обратно её не возвращает (прокрутка страницы заблокирована окном) — окно остаётся уехавшим вверх.
 *
 * Хук держит окно ровно в видимой части экрана: пишет в элемент --vv-top и --vv-height (видимая область
 * без клавиатуры), а когда клавиатура закрылась — возвращает страницу туда, где она была при открытии окна.
 */
export const useKeyboardViewport = (ref: RefObject<HTMLElement>) => {
  useEffect(() => {
    const el = ref.current
    const vv = window.visualViewport
    if (!el || !vv) return
    const startY = window.scrollY
    const restore = () => {
      if (window.scrollY !== startY) window.scrollTo(0, startY)
    }
    const update = () => {
      el.style.setProperty('--vv-top', `${vv.offsetTop}px`)
      el.style.setProperty('--vv-height', `${vv.height}px`)
      // Клавиатура закрылась: видимая область снова во весь экран
      if (vv.height >= window.innerHeight - 1) restore()
    }
    // iOS после скрытия клавиатуры не всегда шлёт resize: проверяем ещё и после потери фокуса
    const onFocusOut = () => setTimeout(update, 250)
    update()
    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    el.addEventListener('focusout', onFocusOut)
    return () => {
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
      el.removeEventListener('focusout', onFocusOut)
      restore()
    }
  }, [ref])
}
