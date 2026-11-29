import { useState } from 'react'

import { storageUrl } from '@/shared/config'
import { formatMediaTime } from '@/shared/lib/time'
import { VideoFiles, pickVideoFile } from '@/shared/lib/video-source'

import cl from './ui.module.css'

interface Props extends VideoFiles {
  title?: string | null
  /** Обработано ли видео в HLS: на миниатюре метка HD. */
  hls?: string | null
  onOpen: () => void
  className?: string
}

/**
 * Миниатюра ролика: первый кадр, длительность и кнопка ▶. Клик открывает просмотр с плеером
 * (VideoViewerHost) — в ленте не крутится десяток тяжёлых плееров.
 */
export const VideoTile = ({ file, fileAv1, hls, title, onOpen, className = '' }: Props) => {
  const [duration, setDuration] = useState(0)
  const src = storageUrl(pickVideoFile({ file, fileAv1 }))
  return (
    <button type='button' className={`${cl.tile} ${className}`} onClick={onOpen} title={title || 'Смотреть видео'}>
      {/* #t=0.1 — браузер показывает кадр, а не чёрный экран */}
      <video
        className={cl.preview}
        src={`${src}#t=0.1`}
        preload='metadata'
        muted
        playsInline
        onLoadedMetadata={(e) => setDuration(e.currentTarget.duration)}
      />
      <span className={cl.play} aria-hidden>
        <svg viewBox='0 0 24 24' width='26' height='26'>
          <path d='M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z' fill='currentColor' />
        </svg>
      </span>
      {hls ? <span className={cl.hd}>HD</span> : null}
      {duration > 0 && <span className={cl.duration}>{formatMediaTime(duration)}</span>}
      {title ? <span className={cl.title}>{title}</span> : null}
    </button>
  )
}
