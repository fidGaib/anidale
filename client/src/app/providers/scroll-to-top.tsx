import { useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigationType } from 'react-router-dom'

/** Прокрутка без анимации: у html стоит плавная прокрутка, а страница должна сразу открыться на месте. */
const jump = (top: number) => window.scrollTo({ top, behavior: 'instant' as ScrollBehavior })

/** Сколько ждать, пока страница догрузится до запомненного места при «назад». */
const RESTORE_MS = 2000

/**
 * Переход на другую страницу начинается сверху. «Назад/вперёд» возвращает туда, где была страница:
 * позиция запоминается по записи истории и восстанавливается, когда содержимое догрузится.
 * Смена только ?параметров (фильтры, окно поста) прокрутку не трогает.
 */
export const ScrollToTop = () => {
  const { pathname, key } = useLocation()
  const navigationType = useNavigationType()
  const previous = useRef({ pathname, key })
  const positions = useRef(new Map<string, number>())

  useLayoutEffect(() => {
    if ('scrollRestoration' in history) history.scrollRestoration = 'manual'
    // Место текущей записи истории обновляется по ходу прокрутки: к моменту ухода новая
    // страница уже может быть короче и сдвинуть прокрутку
    const save = () => positions.current.set(previous.current.key, window.scrollY)
    window.addEventListener('scroll', save, { passive: true })
    return () => window.removeEventListener('scroll', save)
  }, [])

  useLayoutEffect(() => {
    const prev = previous.current
    previous.current = { pathname, key }
    if (prev.pathname === pathname) return

    if (navigationType !== 'POP') {
      jump(0)
      return
    }
    const target = positions.current.get(key) ?? 0
    jump(target)
    if (target === 0) return
    // Страница ещё грузится и короче нужного — пробуем, пока не дотянемся или не выйдет время
    const started = Date.now()
    const timer = window.setInterval(() => {
      if (Math.abs(window.scrollY - target) <= 1 || Date.now() - started > RESTORE_MS) stop()
      else jump(target)
    }, 50)
    const stop = () => {
      window.clearInterval(timer)
      window.removeEventListener('wheel', stop)
      window.removeEventListener('touchstart', stop)
    }
    // Пользователь сам крутит — не мешаем
    window.addEventListener('wheel', stop, { passive: true })
    window.addEventListener('touchstart', stop, { passive: true })
    return stop
  }, [pathname, key, navigationType])

  return null
}
