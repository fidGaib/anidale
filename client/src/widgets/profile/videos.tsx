import { useMutation, useQuery } from '@apollo/client'
import { useEffect, useState } from 'react'

import { usePostSync } from '@/features/post-viewer/sync'
import { storageUrl } from '@/shared/config'
import { pickVideoFile } from '@/shared/lib/video-source'
import { openVideo } from '@/shared/lib/video-viewer'
import { GET_SAVED_VIDEOS, GET_VIDEOS, REMOVE_VIDEO, SAVE_VIDEO } from '@/shared/graphql/documents/videos'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import ButtonUI from '@/shared/ui/button'
import { DeleteIcon } from '@/shared/ui/delete-icon'
import { Tabs } from '@/shared/ui/tabs'

import cl from './videos.module.css'

const PAGE = 24

interface Video {
  id: number
  title: string
  file: string
  fileAv1?: string | null
  hls?: string | null
  size: number
  type: string
  date: unknown
  postId?: number | null
  saved?: boolean | null
  savedAt?: unknown
  user?: { id?: number | null; login?: string | null; avatar?: string | null } | null
}

type Album = 'all' | 'saved'

interface Props {
  id: number
  isOwn: boolean
  /** Открыть окно загрузки нового видео; нет — загрузка выключена, плитки «Добавить видео» нет. */
  onAdd?: () => void
  /** Изменение числа видео для счётчика профиля: -1 после удаления. */
  onCountChange: (delta: number) => void
}

const videoSrc = (video: Video) => storageUrl(pickVideoFile(video))

/** Вкладка «Видео»: ролики из постов и отдельный альбом, сохранённые, загрузка и полноэкранный просмотр. */
export const ProfileVideos = ({ id, isOwn, onAdd, onCountChange }: Props) => {
  const [album, setAlbum] = useState<Album>('all')

  const profileQuery = useQuery(GET_VIDEOS, {
    variables: { id, limit: PAGE, offset: 0 },
    skip: !id || album === 'saved',
    fetchPolicy: 'network-only',
  })
  const savedQuery = useQuery(GET_SAVED_VIDEOS, {
    variables: { limit: PAGE, offset: 0 },
    skip: !isOwn || album !== 'saved',
    fetchPolicy: 'network-only',
  })

  const activeQuery = album === 'saved' ? savedQuery : profileQuery
  const videos: Video[] = (album === 'saved' ? savedQuery.data?.getSavedVideos : profileQuery.data?.getVideos) ?? []
  const [removeVideo, removeResult] = useMutation(REMOVE_VIDEO)
  const [saveVideo, saveResult] = useMutation(SAVE_VIDEO)
  const [hasMore, setHasMore] = useState(false)

  useEffect(() => {
    setAlbum('all')
  }, [id])

  // Следующая страница есть, только если текущая пришла целиком
  useEffect(() => {
    setHasMore(videos.length === PAGE)
  }, [album, videos.length])

  // Сохранили или убрали видео в окне просмотра — список «Сохранённые» обновляется
  const refetchActive = activeQuery.refetch
  useEffect(() => {
    const onChange = () => void refetchActive()
    window.addEventListener('saved-videos-changed', onChange)
    return () => window.removeEventListener('saved-videos-changed', onChange)
  }, [refetchActive])

  const open = (video: Video) =>
    openVideo(
      {
        id: video.id,
        title: video.title,
        file: video.file,
        fileAv1: video.fileAv1,
        hls: video.hls,
        ownerId: video.user?.id,
        ownerLogin: video.user?.login,
        ownerAvatar: video.user?.avatar,
        saved: video.saved,
      },
      video.postId ?? null,
    )

  const remove = async (video: Video) => {
    try {
      await removeVideo({ variables: { id: video.id } })
      // Ролик из поста пропадает и в карточке поста на стене
      if (video.postId) usePostSync.getState().publish({ id: video.postId, removedVideoId: video.id })
      onCountChange(-1)
      await profileQuery.refetch()
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  const toggleSaved = async (video: Video, saved: boolean) => {
    try {
      await saveVideo({ variables: { id: video.id, saved } })
      await activeQuery.refetch()
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  const loadMore = async () => {
    const result = await activeQuery.fetchMore({ variables: { offset: videos.length } })
    const page =
      album === 'saved'
        ? (result.data as unknown as typeof savedQuery.data)?.getSavedVideos
        : (result.data as unknown as typeof profileQuery.data)?.getVideos
    setHasMore((page?.length ?? 0) === PAGE)
  }

  const actionError = removeResult.error || saveResult.error
  const actionMessage =
    actionError?.message ||
    activeQuery.error?.message ||
    (removeResult.loading ? 'Удаление...' : '') ||
    (saveResult.loading ? 'Сохранение...' : '')

  return (
    <div className={`playground ${cl.wrap}`}>
      {isOwn && (
        <Tabs
          className={cl.albumTabs}
          items={[
            { id: 'all', title: 'Мои видео' },
            { id: 'saved', title: 'Сохранённые' },
          ]}
          value={album}
          onChange={setAlbum}
        />
      )}

      {actionMessage && <p className={cl.message}>{actionMessage}</p>}

      {videos.length === 0 && !activeQuery.loading ? (
        <div className={cl.empty}>
          <ImageLoading src='/icons/video.svg' className={cl.emptyIcon} />
          <p>
            {album === 'saved'
              ? 'Вы ещё не сохранили ни одного видео'
              : isOwn
              ? 'Добавьте видео или опубликуйте пост с роликом'
              : 'Видео пока нет'}
          </p>
        </div>
      ) : (
        <div className={cl.grid}>
          {isOwn && album === 'all' && onAdd && (
            <>
              <button type='button' className={`${cl.tile} ${cl.add}`} onClick={onAdd} title='Добавить видео'>
                <ImageLoading src='/icons/video.svg' className={cl.addIcon} />
                <span>Добавить видео</span>
              </button>
            </>
          )}

          {videos.map((video) => (
            <div key={video.id} className={cl.tile}>
              <video
                className={cl.preview}
                src={videoSrc(video)}
                preload='metadata'
                muted
                playsInline
                onClick={() => open(video)}
              />
              <button type='button' className={cl.play} title='Смотреть видео' onClick={() => open(video)}>
                ▶
              </button>
              {video.hls ? <span className={cl.hd}>HD</span> : null}
              <span className={cl.title}>{video.title}</span>
              {album === 'saved' && (
                <button
                  type='button'
                  className={cl.remove}
                  title='Убрать из сохранённых'
                  onClick={(e) => {
                    e.stopPropagation()
                    void toggleSaved(video, false)
                  }}
                >
                  <DeleteIcon />
                </button>
              )}
              {isOwn && album === 'all' && (
                <button
                  type='button'
                  className={cl.remove}
                  title={video.postId === null ? 'Удалить видео' : 'Удалить видео (пост останется)'}
                  onClick={(e) => {
                    e.stopPropagation()
                    void remove(video)
                  }}
                >
                  <DeleteIcon />
                </button>
              )}
            </div>
          ))}
        </div>
      )}

      {hasMore && (
        <div className={cl.more}>
          <ButtonUI onClick={loadMore} disabled={activeQuery.loading}>
            Показать ещё
          </ButtonUI>
        </div>
      )}

    </div>
  )
}
