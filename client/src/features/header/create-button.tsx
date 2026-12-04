import { useEffect, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import { assetUrl } from '@/shared/config'

import cl from './create-button.module.css'
import { useCreateSheet } from './create-sheet'

/**
 * Плавающая кнопка «Создать» (лента и своя страница), как в приложении: открывает меню «Создать».
 * Прячется при прокрутке вниз и появляется при прокрутке вверх.
 */
export const CreateButton = () => {
  const show = useCreateSheet((s) => s.show)
  const signedIn = useRefreshStore((s) => (s.refreshData.id ?? 0) > 0)
  const [visible, setVisible] = useState(true)

  useEffect(() => {
    let last = window.scrollY
    const onScroll = () => {
      const y = window.scrollY
      if (Math.abs(y - last) < 6) return
      setVisible(y < last || y < 80)
      last = y
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  if (!signedIn) return null
  return (
    <button type='button' className={`playground ${cl.button}`} data-hidden={!visible || undefined} onClick={show} aria-haspopup='dialog'>
      <img src={assetUrl('icons/plus.svg')} alt='' />
      Создать
    </button>
  )
}
