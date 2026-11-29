import { useEffect, useRef, useState } from 'react'

import cl from './ui.module.css'

export interface MoreMenuItem {
  label: string
  onClick: () => void
  danger?: boolean
  disabled?: boolean
}

/** Кнопка «…» с выпадающим списком действий. Закрывается кликом мимо и Escape. */
export const MoreMenu = ({ items, label }: { items: MoreMenuItem[]; label: string }) => {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  return (
    <div className={cl.more} ref={ref}>
      <button
        type='button'
        className={`${cl.iconBtn} ${open ? cl.iconBtnActive : ''}`}
        aria-label={label}
        aria-haspopup='menu'
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <svg viewBox='0 0 24 24' width='20' height='20' aria-hidden>
          <circle cx='5' cy='12' r='2' fill='currentColor' />
          <circle cx='12' cy='12' r='2' fill='currentColor' />
          <circle cx='19' cy='12' r='2' fill='currentColor' />
        </svg>
      </button>
      {open && (
        <ul className={`playground ${cl.moreList}`} role='menu'>
          {items.map((item) => (
            <li key={item.label}>
              <button
                type='button'
                role='menuitem'
                disabled={item.disabled}
                className={`${cl.moreItem} ${item.danger ? cl.moreDanger : ''}`}
                onClick={() => {
                  setOpen(false)
                  item.onClick()
                }}
              >
                {item.label}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
