import { useEffect, useState } from 'react'

import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'

import cl from './ui.module.css'

interface Props {
  src: string
  /** Имя: первая буква показывается, когда аватара нет или он не загрузился. */
  name?: string
  /** Диаметр в пикселях. */
  size?: number
  /** Зелёная точка «в сети» в углу. */
  online?: boolean
  className?: string
}

/** Круглый аватар собеседника. Без картинки — буква имени на фоне в цвет акцента. */
export const Avatar = ({ src, name = '', size = 40, online = false, className = '' }: Props) => {
  const url = useSrcAvatar(src)
  const [failed, setFailed] = useState(false)
  useEffect(() => setFailed(false), [url])
  const letter = name.trim().charAt(0).toUpperCase() || '?'
  return (
    <span className={`${cl.avatar} ${className}`} style={{ width: size, height: size, fontSize: size * 0.42 }}>
      {url && !failed ? (
        <img src={url} alt='' loading='lazy' onError={() => setFailed(true)} />
      ) : (
        <span className={cl.avatarLetter}>{letter}</span>
      )}
      {online && <span className={cl.onlineDot} title='В сети' data-testid='online-dot' />}
    </span>
  )
}
