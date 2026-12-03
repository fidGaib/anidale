import { useMutation } from '@apollo/client'
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { PostBody } from '@/features/post-viewer/post-body'
import { storageUrl } from '@/shared/config'
import { SAVE_VIDEO } from '@/shared/graphql/documents/videos'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { pickUserVideoSource } from '@/shared/lib/video-source'
import { useVideoViewer } from '@/shared/lib/video-viewer'
import { VideoPlayer } from '@/shared/ui/video-player'

import cl from './ui.module.css'

/**
 * Просмотр видео: тёмный фон, плеер с выбором качества, справа — пост с лайками, просмотрами
 * и комментариями (для видео из альбома — название и автор). Esc или клик по фону закрывает.
 */
export const VideoViewerHost = () => {
  const video = useVideoViewer((s) => s.video)
  const postId = useVideoViewer((s) => s.postId)
  const close = useVideoViewer((s) => s.close)
  const myId = useRefreshStore((s) => s.refreshData.id) ?? 0
  const avatar = useSrcAvatar(video?.ownerAvatar ?? '')
  const [saved, setSaved] = useState(false)
  const [saveVideo, saveResult] = useMutation(SAVE_VIDEO)

  useEffect(() => setSaved(!!video?.saved), [video])

  useEffect(() => {
    if (!video) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || document.fullscreenElement) return
      e.stopPropagation()
      close()
    }
    // capture: Esc закрывает видео раньше, чем окно поста под ним
    window.addEventListener('keydown', onKey, true)
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      window.removeEventListener('keydown', onKey, true)
      document.body.style.overflow = previous
    }
  }, [video, close])

  if (!video) return null
  const { src, fallback } = pickUserVideoSource(video)
  const canSave = myId > 0 && !!video.ownerId && video.ownerId !== myId

  const toggleSaved = async () => {
    const next = !saved
    try {
      await saveVideo({ variables: { id: video.id, saved: next } })
      setSaved(next)
      window.dispatchEvent(new CustomEvent('saved-videos-changed', { detail: { id: video.id, saved: next } }))
    } catch {
      // Ошибку покажет подпись кнопки
    }
  }

  return (
    <div className={cl.overlay} role='dialog' aria-label='Просмотр видео'>
      <div className={cl.stage} onMouseDown={(e) => e.target === e.currentTarget && close()}>
        <div className={cl.topBar}>
          <span className={cl.title}>{video.title}</span>
          <span className={cl.spacer} />
          {canSave && (
            <button
              type='button'
              className={`${cl.topButton} ${cl.saveButton} ${saved ? cl.saveActive : ''}`}
              onClick={() => void toggleSaved()}
              disabled={saveResult.loading}
              title={saved ? 'Убрать из сохранённых' : 'Сохранить видео'}
            >
              {saved ? '★ В сохранённых' : '☆ Сохранить'}
            </button>
          )}
          <a className={cl.topButton} href={storageUrl(video.file)} download title='Скачать'>
            ⭳
          </a>
          <button type='button' className={cl.topButton} onClick={close} title='Закрыть (Esc)'>
            ✕
          </button>
        </div>
        <div className={cl.frame}>
          <VideoPlayer key={video.id} src={src} fallback={fallback} autoPlay />
        </div>
      </div>

      <aside className={`playground ${cl.side}`}>
        {postId !== null ? (
          <PostBody key={postId} postId={postId} withImages={false} onNavigate={close} />
        ) : (
          <div className={cl.info}>
            <h2 className={cl.infoTitle}>{video.title}</h2>
            {video.ownerId ? (
              <Link to={`/profile/${video.ownerId}`} className={cl.author} onClick={close}>
                {avatar && <img src={avatar} alt='' />}
                <span>{video.ownerLogin || 'Автор'}</span>
              </Link>
            ) : null}
          </div>
        )}
      </aside>
    </div>
  )
}
