import { HTMLAttributes, MutableRefObject, createContext, useContext, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

import cl from './styles.module.css'

/**
 * Выпадающее меню: открывается нажатием на шапку, закрывается нажатием вне меню, Escape или выбором пункта.
 * Раньше меню держалось на :focus кнопки, а Safari на iPhone не ставит фокус по нажатию — меню не открывалось.
 * На телефоне меню — шторка снизу с подложкой; обе выносятся в body, чтобы быть поверх нижней панели и кнопки «Создать»
 * (карточка поста — свой слой, z-index изнутри неё не поднимается выше), а нажатие мимо меню не доходило до того, что под ним.
 */
const PHONE = '(max-width: 600px)'
const isPhone = () => window.matchMedia?.(PHONE).matches ?? false

const DropdownContext = createContext<{
  open: boolean
  setOpen: (v: boolean | ((v: boolean) => boolean)) => void
  bodyRef: MutableRefObject<HTMLUListElement | null>
}>({
  open: false,
  setOpen: () => undefined,
  bodyRef: { current: null },
})

const Dropdown: React.FC<HTMLAttributes<HTMLElement>> = ({ className, children, ...rest }) => {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  const bodyRef = useRef<HTMLUListElement | null>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node
      // Меню в портале — не потомок обёртки в DOM, поэтому проверяем и его
      if (ref.current?.contains(target) || bodyRef.current?.contains(target)) return
      // На телефоне нажатие мимо меню ловит подложка: она и закрывает
      if (!isPhone()) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('pointerdown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  return (
    <DropdownContext.Provider value={{ open, setOpen, bodyRef }}>
      <div ref={ref} className={`${cl.dropdownWrapper} ${className ?? ''}`} {...rest}>
        {children}
      </div>
    </DropdownContext.Provider>
  )
}

const DropdownHeader: React.FC<HTMLAttributes<HTMLElement>> = ({ className, children, onClick, ...rest }) => {
  const { open, setOpen } = useContext(DropdownContext)
  return (
    <button
      type='button'
      className={`${cl.dropdownHeader} ${className ?? ''}`}
      aria-haspopup='menu'
      aria-expanded={open}
      onClick={(e) => {
        onClick?.(e)
        setOpen((v) => !v)
      }}
      {...rest}
    >
      {children}
    </button>
  )
}

const DropdownBody: React.FC<HTMLAttributes<HTMLElement>> = ({ className, children, onClick, ...rest }) => {
  const { open, setOpen, bodyRef } = useContext(DropdownContext)
  const list = (
    <ul
      ref={bodyRef}
      className={`${cl.dropdownBody} ${className ?? ''}`}
      data-open={open || undefined}
      data-scroll-lock-mobile={open || undefined}
      role='menu'
      onClick={(e) => {
        onClick?.(e)
        // Выбрали пункт — меню закрывается
        if ((e.target as HTMLElement).closest('li')) setOpen(false)
      }}
      {...rest}
    >
      {children}
    </ul>
  )
  if (!open || !isPhone()) return list
  return createPortal(
    <>
      <div className={cl.backdrop} aria-hidden='true' onClick={() => setOpen(false)} />
      {list}
    </>,
    document.body,
  )
}

export default Object.assign(Dropdown, { Header: DropdownHeader, Body: DropdownBody })
