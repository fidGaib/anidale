import { useEffect, useState } from 'react'

import { useCreateSheet } from '@/features/header'
import { assetUrl } from '@/shared/config'

import cl from './create-button.module.css'

/**
 * Плавающая кнопка «Создать» на своей странице, как в приложении: открывает меню «Создать».
 * Прячется при прокрутке вниз и появляется при прокрутке вверх.
 */
export const CreateButton = () => {
  const show = useCreateSheet((s) => s.show)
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

  return (
    <button type='button' className={`playground ${cl.button}`} data-hidden={!visible || undefined} onClick={show} aria-haspopup='dialog'>
      <img src={assetUrl('icons/plus.svg')} alt='' />
      Создать
    </button>
  )
}
