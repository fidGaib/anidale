import { useMutation } from '@apollo/client'
import { type PointerEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { useDarkModeStore } from '@/shared/lib/theme'
import { useRefreshStore } from '@/entities/session'
import { CommunityAvatar } from '@/entities/community'
import { SAVE_VIDEO } from '@/shared/graphql/documents/videos'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { imageSrcSet, imageUrl } from '@/shared/lib/image-source'
import { toOriginal } from '@/shared/lib/original-image'
import { openPhotos } from '@/shared/lib/photo-viewer'
import { openVideo } from '@/shared/lib/video-viewer'
import { OriginalBadge } from '@/shared/ui/original-badge'
import { VideoTile } from '@/shared/ui/video-tile'

import { CommentIcon, HeartIcon, ShareIcon, ViewsIcon } from './action-icons'
import { GRID_MAX, gridRatio, gridRows } from './grid'
import cl from './ui.module.css'

interface PostOwnerData {
  user?: { id?: number | null; login?: string | null; avatar?: string | null } | null
  /** Запись на стене сообщества: автором показывается сообщество. */
  community?: { id: number; name: string; avatar: string } | null
}

export const PostOwner = ({ post }: { post: PostOwnerData }) => {
  const theme = useDarkModeStore((store) => store.theme)
  const avatar = useSrcAvatar(post?.user?.avatar || '')
  if (post.community) {
    return (
      <Link
        to={`/community/${post.community.id}`}
        className={cl.wrappOwner}
        style={{ color: `${theme === 'dark' ? 'gray' : '#000'}` }}
      >
        <CommunityAvatar name={post.community.name} avatar={post.community.avatar} size={40} />
        {post.community.name}
      </Link>
    )
  }
  return (
    <Link
      to={`/profile/${post?.user?.id}`}
      className={cl.wrappOwner}
      style={{ color: `${theme === 'dark' ? 'gray' : '#000'}` }}
    >
      <ImageLoading src={avatar} alt='anidale' />
      {post?.user?.login}
    </Link>
  )
}
interface ActionProps {
  liked: boolean
  likesCount: number
  commentsCount: number
  commentsOpen: boolean
  /** Гость не может ставить лайки: подсказываем и не реагируем на клик. */
  canLike: boolean
  onLike: () => void
  onToggleComments: () => void
  repostsCount?: number
  /** Просмотры: показываются справа, если они есть. */
  views?: number
  /** Нажали «Поделиться»; без обработчика кнопки нет. */
  onShare?: () => void
  /** Что показать справа вместо просмотров (в ленте — время записи). */
  trailing?: ReactNode
}
export const PostActionWrapp = ({
  liked,
  likesCount,
  commentsCount,
  commentsOpen,
  canLike,
  onLike,
  onToggleComments,
  repostsCount = 0,
  views = 0,
  onShare,
  trailing,
}: ActionProps) => {
  return (
    <div className={cl.wrappActions}>
      <button
        type='button'
        className={`${cl.icon} ${liked ? cl.liked : ''}`}
        title={canLike ? (liked ? 'Убрать лайк' : 'Нравится') : 'Войдите, чтобы ставить лайки'}
        aria-pressed={liked}
        aria-disabled={!canLike}
        onClick={canLike ? onLike : undefined}
      >
        <HeartIcon filled={liked} />
        {likesCount > 0 && <span className={cl.count}>{likesCount}</span>}
      </button>
      <button
        type='button'
        className={`${cl.icon} ${commentsOpen ? cl.iconActive : ''}`}
        title='Комментарии'
        aria-expanded={commentsOpen}
        onClick={onToggleComments}
      >
        <CommentIcon />
        {commentsCount > 0 && <span className={cl.count}>{commentsCount}</span>}
      </button>
      {onShare && (
        <button type='button' className={cl.icon} title='Поделиться' onClick={onShare}>
          <ShareIcon />
          {repostsCount > 0 && <span className={cl.count}>{repostsCount}</span>}
        </button>
      )}
      {trailing !== undefined ? (
        <div className={cl.trailing}>{trailing}</div>
      ) : (
        <div className={`${cl.icon} ${cl.views}`} title='Просмотры'>
          <ViewsIcon />
          <span className={cl.count}>{views}</span>
        </div>
      )}
    </div>
  )
}
interface PostImagesProps {
  images?:
    | ({
        id?: number | null
        high?: string | null
        small?: string | null
        medium?: string | null
        saved?: boolean | null
        original?: string | null
        originalSize?: number | null
        width?: number | null
        height?: number | null
      } | null)[]
    | null
  /** Автор поста: чужие картинки можно сохранить в «Сохранённые». */
  ownerId?: number
  /** Пост, которому принадлежат картинки: в просмотре рядом покажутся описание, лайки и комментарии. */
  postId?: number | null
  /** Дополнительный класс обёртки: в ленте фото растягиваются до краёв карточки. */
  className?: string
  /** Вид: slider — по одной со свайпом, grid — сеткой без пустых мест. */
  layout?: 'grid' | 'slider'
}

interface PostVideosProps {
  videos?:
    | ({
        id?: number | null
        title?: string | null
        file?: string | null
        fileAv1?: string | null
        hls?: string | null
        type?: string | null
        saved?: boolean | null
      } | null)[]
    | null
  /** Автор поста: чужие видео можно сохранить. */
  ownerId?: number
  /** Пост с видео: в просмотре справа покажутся лайки, просмотры и комментарии. */
  postId?: number | null
}

/** Кнопка «Сохранить» под чужим видео поста. */
export const SaveVideoButton = ({ id, saved }: { id: number; saved: boolean }) => {
  const [state, setState] = useState(saved)
  const [save, { loading, error }] = useMutation(SAVE_VIDEO)
  const toggle = async () => {
    const next = !state
    try {
      await save({ variables: { id, saved: next } })
      setState(next)
    } catch {
      // Текст ошибки показывается под кнопкой
    }
  }
  return (
    <>
      <button
        type='button'
        className={`${cl.saveVideo} ${state ? cl.saveVideoActive : ''}`}
        disabled={loading}
        onClick={() => void toggle()}
      >
        {state ? '★ В сохранённых' : '☆ Сохранить'}
      </button>
      {error && <span className={cl.saveVideoError}>{error.message}</span>}
    </>
  )
}

/** Видео, прикреплённые к посту: миниатюры, клик открывает плеер с постом справа. */
export const PostVideos = ({ videos, ownerId, postId = null }: PostVideosProps) => {
  const myId = useRefreshStore((state) => state.refreshData.id) ?? 0
  if (!videos?.length) return <></>

  return (
    <div className={cl.wrappVideos}>
      {videos.map((video, index) =>
        video?.file ? (
          <div key={`${video.id ?? index}-${video.file}`} className={cl.videoCard}>
            <VideoTile
              file={video.file}
              fileAv1={video.fileAv1}
              hls={video.hls}
              onOpen={() =>
                openVideo(
                  {
                    id: video.id ?? 0,
                    title: video.title ?? '',
                    file: video.file ?? '',
                    fileAv1: video.fileAv1,
                    hls: video.hls,
                    ownerId,
                    saved: video.saved,
                  },
                  postId,
                )
              }
            />
            {video.title ? <span className={cl.videoTitle}>{video.title}</span> : null}
            {myId > 0 && ownerId !== undefined && ownerId !== myId && video.id ? (
              <SaveVideoButton id={video.id} saved={!!video.saved} />
            ) : null}
          </div>
        ) : null,
      )}
    </div>
  )
}

export const PostImages = ({ images, postId, ownerId, className = '', layout = 'slider' }: PostImagesProps) => {
  const scrollerRef = useRef<HTMLDivElement>(null)
  const myId = useRefreshStore((state) => state.refreshData.id) ?? 0
  const [index, setIndex] = useState(0)
  // Перетаскивание мышью: откуда начали и было ли движение (тогда клик не открывает просмотр)
  const drag = useRef<{ x: number; left: number; moved: boolean } | null>(null)
  const dragged = useRef(false)
  // Сохранение в просмотре меняет отметку и здесь: иначе при повторном открытии кнопка покажет старое состояние
  const [savedOverride, setSavedOverride] = useState<Record<number, boolean>>({})
  useEffect(() => {
    const onChange = (e: Event) => {
      const detail = (e as CustomEvent<{ source?: string; id?: number; saved?: boolean }>).detail
      if (detail?.source === 'POST' && detail.id !== undefined && detail.saved !== undefined) {
        setSavedOverride((prev) => ({ ...prev, [detail.id as number]: detail.saved as boolean }))
      }
    }
    window.addEventListener('saved-photos-changed', onChange)
    return () => window.removeEventListener('saved-photos-changed', onChange)
  }, [])

  if (!images?.length) return <></>
  const count = images.length

  const goTo = (next: number) => {
    const scroller = scrollerRef.current
    if (!scroller) return
    const target = Math.max(0, Math.min(count - 1, next))
    scroller.scrollTo({ left: target * scroller.clientWidth, behavior: 'smooth' })
  }

  const onScroll = () => {
    const scroller = scrollerRef.current
    if (!scroller || !scroller.clientWidth) return
    setIndex(Math.round(scroller.scrollLeft / scroller.clientWidth))
  }

  // Пальцем листает сам браузер (scroll-snap); мышью — тянем вручную и докручиваем до ближайшего фото
  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    // Клик после перетаскивания может не дойти до фото (захват указателя), поэтому метку снимаем здесь
    dragged.current = false
    const scroller = scrollerRef.current
    if (e.pointerType !== 'mouse' || e.button !== 0 || count < 2 || !scroller) return
    drag.current = { x: e.clientX, left: scroller.scrollLeft, moved: false }
  }
  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const scroller = scrollerRef.current
    const state = drag.current
    if (!state || !scroller) return
    const dx = e.clientX - state.x
    if (!state.moved && Math.abs(dx) < 5) return
    if (!state.moved) {
      state.moved = true
      scroller.setPointerCapture(e.pointerId)
      scroller.dataset.dragging = '1'
    }
    scroller.scrollLeft = state.left - dx
  }
  const onPointerUp = (e: PointerEvent<HTMLDivElement>) => {
    const scroller = scrollerRef.current
    const state = drag.current
    drag.current = null
    if (!state?.moved || !scroller) return
    dragged.current = true
    const dx = e.clientX - state.x
    const from = Math.round(state.left / scroller.clientWidth)
    // Хватает короткого рывка: дальше чем на 15% ширины — следующее фото
    const shift = Math.abs(dx) > scroller.clientWidth * 0.15 ? (dx < 0 ? 1 : -1) : 0
    goTo(from + shift)
    // Доводку (scroll-snap) возвращаем, когда докрутка закончится: включённая посреди анимации, она её обрывает
    const release = () => {
      clearTimeout(timer)
      scroller.removeEventListener('scrollend', release)
      delete scroller.dataset.dragging
    }
    const timer = setTimeout(release, 600)
    scroller.addEventListener('scrollend', release)
  }

  // В просмотр уходит лучшее качество, какое есть
  const photos = images.flatMap((image) => {
    const path = image?.high || image?.medium
    if (!path) return []
    const canSave = myId > 0 && ownerId !== undefined && ownerId !== myId && !!image?.id
    return [
      {
        src: imageUrl(path),
        original: toOriginal(image),
        ...(canSave
          ? {
              save: {
                source: 'POST',
                id: image?.id as number,
                postId: postId ?? null,
                ownerId: ownerId as number,
                saved: savedOverride[image?.id as number] ?? !!image?.saved,
              },
            }
          : {}),
      },
    ]
  })

  // Ширина ячейки сетки для srcset: доля ряда от ширины поста (до 680px на компьютере, вся ширина экрана на телефоне).
  // С точной шириной браузер не возьмёт вариант 480px для ячейки шире 480 — иначе картинка растягивается и мылится.
  const cellSizes = (share: number) =>
    `(max-width: 700px) ${Math.ceil(share * 100)}vw, ${Math.ceil(share * 680)}px`

  if (layout === 'grid' && count > 1) {
    const rows = gridRows(images.map((image) => gridRatio(image?.width, image?.height)))
    const hidden = count - GRID_MAX
    return (
      <div className={`${cl.wrappImages} ${cl.grid} ${className}`}>
        {rows.map((row) => (
          <div key={row.cells[0].index} className={cl.gridRow} style={{ aspectRatio: String(row.aspect) }}>
            {row.cells.map(({ index: i, ratio }) => {
              const image = images[i]
              const more = hidden > 0 && i === GRID_MAX - 1
              return (
                <button
                  key={`${image?.id ?? i}-${image?.medium ?? ''}`}
                  type='button'
                  className={cl.gridCell}
                  style={{ flexGrow: ratio }}
                  aria-label={more ? `Ещё ${hidden} фото` : `Фото ${i + 1}`}
                  onClick={() => openPhotos(photos, i, postId ?? null)}
                >
                  <img
                    src={imageUrl(image?.medium || image?.small)}
                    srcSet={imageSrcSet(image?.medium)}
                    sizes={cellSizes(ratio / row.aspect)}
                    alt=''
                    loading='lazy'
                    draggable={false}
                  />
                  {more && <span className={cl.gridMore}>+{hidden}</span>}
                </button>
              )
            })}
          </div>
        ))}
      </div>
    )
  }

  // Высота по пропорциям первого фото, как во ВКонтакте: от 4:5 (портрет) до 16:9
  const first = images[0]
  const ratio = first?.width && first?.height ? first.width / first.height : 4 / 3
  const aspect = Math.min(16 / 9, Math.max(4 / 5, ratio))

  return (
    <div className={`${cl.wrappImages} ${className}`} style={{ aspectRatio: String(aspect) }}>
      <div
        className={cl.scroller}
        ref={scrollerRef}
        onScroll={onScroll}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
        onDragStart={(e) => e.preventDefault()}
      >
        {images.map((image, i) => (
          <div
            key={`${image?.id ?? i}-${image?.medium ?? ''}`}
            className={cl.imageSlide}
            onClick={() => {
              if (dragged.current) {
                dragged.current = false
                return
              }
              openPhotos(photos, i, postId ?? null)
            }}
          >
            <OriginalBadge original={toOriginal(image)} />
            <ImageLoading className={cl.small} src={imageUrl(image?.small)} />
            <ImageLoading
              className={cl.medium}
              src={imageUrl(image?.medium)}
              srcSet={imageSrcSet(image?.medium)}
              sizes='(max-width: 700px) 100vw, 680px'
            />
          </div>
        ))}
      </div>
      {count > 1 && (
        <>
          {index > 0 && (
            <button
              type='button'
              aria-label='Предыдущее изображение'
              className={`${cl.navButton} ${cl.navPrev}`}
              onClick={() => goTo(index - 1)}
            >
              ‹
            </button>
          )}
          {index < count - 1 && (
            <button
              type='button'
              aria-label='Следующее изображение'
              className={`${cl.navButton} ${cl.navNext}`}
              onClick={() => goTo(index + 1)}
            >
              ›
            </button>
          )}
          <div className={cl.dots} role='tablist' aria-label={`Фото ${index + 1} из ${count}`}>
            {images.map((image, i) => (
              <button
                key={`${image?.id ?? i}-dot`}
                type='button'
                role='tab'
                aria-selected={i === index}
                aria-label={`Фото ${i + 1}`}
                className={`${cl.dot} ${i === index ? cl.dotActive : ''}`}
                onClick={() => goTo(i)}
              />
            ))}
          </div>
        </>
      )}
    </div>
  )
}
