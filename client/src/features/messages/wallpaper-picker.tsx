import { useRef, useState } from 'react'

import { useDarkModeStore } from '@/shared/lib/theme'

import cl from './ui.module.css'
import { WALLPAPERS, WallId, compressWallpaper, effectiveWall, useWallpaperStore } from './wallpaper'

/** Маленький чат на обоях: два пузыря, чтобы было видно, как читается текст. */
const Preview = ({ wall, image, theme }: { wall: WallId; image?: string; theme: string }) => (
  <span
    className={`${cl.wall} ${cl.wallPreview}`}
    data-wall={wall}
    data-theme={theme}
    style={image ? { backgroundImage: `url(${image})` } : undefined}
  >
    <span className={`${cl.wallBubble}`} />
    <span className={`${cl.wallBubble} ${cl.wallBubbleMine}`} />
  </span>
)

/** Выбор обоев: готовые варианты (под текущую тему) и своя картинка. Общий для всех диалогов. */
export const WallpaperPicker = () => {
  const theme = useDarkModeStore((s) => (s.theme === 'dark' ? 'dark' : 'light'))
  const wall = useWallpaperStore((s) => s.wall)
  const image = useWallpaperStore((s) => s.image)
  const setWall = useWallpaperStore((s) => s.setWall)
  const setImage = useWallpaperStore((s) => s.setImage)
  const input = useRef<HTMLInputElement>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const current = effectiveWall(wall, image)

  const upload = async (file: File | undefined) => {
    if (!file) return
    setBusy(true)
    setError('')
    try {
      setImage(await compressWallpaper(file))
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось загрузить картинку')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={cl.infoScroll}>
      <p className={cl.wallHint}>Обои общие для всех диалогов и сохраняются на этом устройстве.</p>
      <div className={cl.wallGrid}>
        {WALLPAPERS.map((w) => (
          <button
            key={w.id}
            type='button'
            className={`${cl.wallOption} ${current === w.id ? cl.wallOptionActive : ''}`}
            aria-pressed={current === w.id}
            onClick={() => setWall(w.id)}
          >
            <Preview wall={w.id} theme={theme} />
            <span>{w.name}</span>
          </button>
        ))}
        {image && (
          <button
            type='button'
            className={`${cl.wallOption} ${current === 'custom' ? cl.wallOptionActive : ''}`}
            aria-pressed={current === 'custom'}
            onClick={() => setWall('custom')}
          >
            <Preview wall='custom' image={image} theme={theme} />
            <span>Своя</span>
          </button>
        )}
        <button type='button' className={cl.wallOption} disabled={busy} onClick={() => input.current?.click()}>
          <span className={`${cl.wallPreview} ${cl.wallUpload}`}>+</span>
          <span>{busy ? 'Загрузка…' : image ? 'Другая картинка' : 'Своя картинка'}</span>
        </button>
      </div>
      <input
        ref={input}
        type='file'
        accept='image/*'
        hidden
        onChange={(e) => {
          void upload(e.target.files?.[0])
          e.target.value = ''
        }}
      />
      {error && <p className={cl.error}>{error}</p>}
      {image && (
        <div className={cl.older}>
          <button type='button' className={cl.postMore} onClick={() => setImage('')}>
            Удалить свою картинку
          </button>
        </div>
      )}
    </div>
  )
}
