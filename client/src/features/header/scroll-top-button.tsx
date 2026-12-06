import { useEffect, useState } from 'react'

import cl from './scroll-top-button.module.css'

/** После скольких экранов прокрутки появляется кнопка. */
const SHOW_AFTER_SCREENS = 1.5

/** Круглая кнопка «Наверх» у нижнего меню: появляется, когда страница прокручена далеко вниз. */
export const ScrollTopButton = () => {
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    // setState с тем же значением React пропускает — частые события прокрутки не перерисовывают кнопку
    const update = () => setVisible(window.scrollY > window.innerHeight * SHOW_AFTER_SCREENS)
    update()
    window.addEventListener('scroll', update, { passive: true })
    window.addEventListener('resize', update)
    return () => {
      window.removeEventListener('scroll', update)
      window.removeEventListener('resize', update)
    }
  }, [])

  return (
    <button
      type='button'
      className={`playground ${cl.button}`}
      data-hidden={!visible || undefined}
      tabIndex={visible ? 0 : -1}
      aria-hidden={!visible}
      aria-label='Наверх'
      title='Наверх'
      onClick={() => window.scrollTo({ top: 0, behavior: 'smooth' })}
    >
      <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden='true'>
        <path d='M12 19V5M5 12l7-7 7 7' fill='none' stroke='currentColor' strokeWidth='2.2' strokeLinecap='round' strokeLinejoin='round' />
      </svg>
    </button>
  )
}
