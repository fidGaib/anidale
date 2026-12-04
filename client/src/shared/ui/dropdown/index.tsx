import { HTMLAttributes, createContext, useContext, useEffect, useRef, useState } from 'react'

import cl from './styles.module.css'

/**
 * Выпадающее меню: открывается нажатием на шапку, закрывается нажатием вне меню, Escape или выбором пункта.
 * Раньше меню держалось на :focus кнопки, а Safari на iPhone не ставит фокус по нажатию — меню не открывалось.
 */
const DropdownContext = createContext<{ open: boolean; setOpen: (v: boolean | ((v: boolean) => boolean)) => void }>({
  open: false,
  setOpen: () => undefined,
})

const Dropdown: React.FC<HTMLAttributes<HTMLElement>> = ({ className, children, ...rest }) => {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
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
    <DropdownContext.Provider value={{ open, setOpen }}>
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
  const { open, setOpen } = useContext(DropdownContext)
  return (
    <ul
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
}

export default Object.assign(Dropdown, { Header: DropdownHeader, Body: DropdownBody })
