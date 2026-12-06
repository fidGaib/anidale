import { ComponentProps, ReactNode, useEffect, useState } from 'react'

import { PostImages } from '@/entities/post'
import { Track, toTrack, useMusicStore } from '@/features/music/module'
import { PostPoll, toPoll } from '@/features/poll/model'
import { useOpenPost } from '@/features/post-viewer/post-link'
import { client } from '@/shared/api/apollo-client'
import { storageUrl } from '@/shared/config'
import { GET_POST } from '@/shared/graphql/documents/posts'
import { imageUrl } from '@/shared/lib/image-source'
import { toTimestamp } from '@/shared/lib/time'
import { pickVideoFile } from '@/shared/lib/video-source'
import { openVideo } from '@/shared/lib/video-viewer'

import { Avatar } from './avatar'
import { attachmentsSummary, pluralRu, shortAgo } from './post-link'
import cl from './ui.module.css'

/** Строк вложений (видео и треков) в карточке; остальное — «Ещё N» с переходом в пост. */
const MAX_ROWS = 3
/** Вариантов опроса в карточке. */
const MAX_OPTIONS = 3

interface PreviewVideo {
  id: number
  title: string
  file: string
  fileAv1: string
  hls: string
  /** Адрес для кадра-превью. */
  src: string
}

interface PreviewPost {
  author: string
  avatar: string
  date: number
  text: string
  ownerId: number
  /** Фото поста и как автор их разложил: слайдер или сетка, как в ленте. */
  images: NonNullable<ComponentProps<typeof PostImages>['images']>
  layout: 'grid' | 'slider'
  videos: PreviewVideo[]
  tracks: Track[]
  poll: PostPoll | null
  article: { title: string; cover: string; excerpt: string } | null
}

/** Что показать в карточке: автор (сообщество, если пост от него), текст, фото и все вложения. */
const loadPreview = async (id: number): Promise<PreviewPost | null> => {
  const { data } = await client.query({ query: GET_POST, variables: { id }, fetchPolicy: 'cache-first' })
  const p = data.getPost
  if (!p) return null
  // У репоста без своих вложений показываем вложения исходного поста (его фото всегда слайдером)
  const source = p.repostOf
  const own = (p.images ?? []).filter(Boolean)
  const images = own.length > 0 ? own : (source?.images ?? []).filter(Boolean)
  const videos = [...(p.videos ?? []), ...(source?.videos ?? [])].flatMap((v) =>
    v?.file
      ? [
          {
            id: v.id ?? 0,
            title: v.title ?? '',
            file: v.file,
            fileAv1: v.fileAv1 ?? '',
            hls: v.hls ?? '',
            src: storageUrl(pickVideoFile({ file: v.file, fileAv1: v.fileAv1 })),
          },
        ]
      : [],
  )
  return {
    author: p.community?.name || p.user?.login || 'Пользователь',
    avatar: p.community?.avatar || p.user?.avatar || '',
    date: toTimestamp(p.date),
    text: p.description || source?.description || '',
    ownerId: (own.length > 0 ? p.user?.id : source?.user?.id) ?? 0,
    images,
    layout: own.length > 0 && p.imageLayout === 'grid' ? 'grid' : 'slider',
    videos,
    tracks: (p.music ?? []).map(toTrack).filter((t) => t.url),
    poll: toPoll(p.poll ?? source?.poll),
    article: p.article ? { title: p.article.title, cover: p.article.cover, excerpt: p.article.excerpt } : null,
  }
}

const PlayIcon = () => (
  <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden='true'>
    <path d='M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z' fill='currentColor' />
  </svg>
)

const PauseIcon = () => (
  <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden='true'>
    <path d='M7 5h3.5v14H7zM13.5 5H17v14h-3.5z' fill='currentColor' />
  </svg>
)

/** Трек строкой: круглая кнопка воспроизведения через общий плеер, название и исполнитель. */
const TrackRow = ({ track, queue }: { track: Track; queue: Track[] }) => {
  const playing = useMusicStore((s) => s.currentId === track.id && s.isPlaying)
  const playOne = useMusicStore((s) => s.playOne)
  return (
    <button type='button' className={cl.postRow} onClick={() => playOne(track, queue)}>
      <span className={`${cl.postRowIcon} ${cl.postRowPlay}`}>{playing ? <PauseIcon /> : <PlayIcon />}</span>
      <span className={cl.postRowBody}>
        <span className={cl.postRowTitle}>{track.title || 'Без названия'}</span>
        <span className={cl.postRowSub}>{track.artist || 'Неизвестный исполнитель'}</span>
      </span>
    </button>
  )
}

/** Видео строкой: кадр с иконкой play и название; клик открывает просмотр. */
const VideoRow = ({ video, ownerId, postId }: { video: PreviewVideo; ownerId: number; postId: number }) => (
  <button type='button' className={cl.postRow} onClick={() => openVideo({ ...video, ownerId }, postId)}>
    <span className={cl.postRowThumb}>
      <video src={`${video.src}#t=0.1`} preload='metadata' muted playsInline />
      <span className={cl.postPlayBadge}>
        <PlayIcon />
      </span>
    </span>
    <span className={cl.postRowBody}>
      <span className={cl.postRowTitle}>{video.title || 'Видео'}</span>
      <span className={cl.postRowSub}>Видео</span>
    </span>
  </button>
)

/** Опрос: вопрос и первые варианты с долей голосов; голосовать — в самом посте. */
const PollPreview = ({ poll, onOpen }: { poll: PostPoll; onOpen: () => void }) => {
  const total = poll.options.reduce((sum, o) => sum + o.votes, 0)
  const rest = poll.options.length - MAX_OPTIONS
  return (
    <div className={cl.postPoll} onClick={onOpen} title='Открыть опрос'>
      <div className={cl.postPollQuestion}>{poll.question}</div>
      {poll.options.slice(0, MAX_OPTIONS).map((o) => {
        const share = total > 0 ? Math.round((o.votes / total) * 100) : 0
        const mine = poll.myVotes.includes(o.id)
        return (
          <div key={o.id} className={`${cl.postPollOption} ${mine ? cl.postPollMine : ''}`}>
            <span className={cl.postPollBar} style={{ width: `${share}%` }} />
            <span className={cl.postPollText}>{o.text}</span>
            {total > 0 && <span className={cl.postPollShare}>{share}%</span>}
          </div>
        )
      })}
      <div className={cl.postRowSub}>
        {poll.votersCount} {pluralRu(poll.votersCount, 'голос', 'голоса', 'голосов')}
        {rest > 0 && ` · ещё ${rest} ${pluralRu(rest, 'вариант', 'варианта', 'вариантов')}`}
        {poll.closed && ' · завершён'}
      </div>
    </div>
  )
}

/**
 * Пост, отправленный в сообщении ссылкой, — карточкой как в мессенджерах: шапка с автором и кнопкой «Перейти»,
 * начало текста, фото во всю ширину и вложения: видео, музыка, опрос, статья. Пост подгружается по id из ссылки, поэтому так выглядят и старые сообщения.
 * stamp — время сообщения: лежит плашкой поверх фото, а без фото — строкой внизу карточки.
 */
export const PostCard = ({ postId, stamp }: { postId: number; stamp?: ReactNode }) => {
  const openPost = useOpenPost()
  const [post, setPost] = useState<PreviewPost | null>(null)
  const [state, setState] = useState<'loading' | 'ready' | 'gone'>('loading')

  useEffect(() => {
    let alive = true
    setState('loading')
    loadPreview(postId)
      .then((p) => {
        if (!alive) return
        setPost(p)
        setState(p ? 'ready' : 'gone')
      })
      .catch(() => alive && setState('gone'))
    return () => {
      alive = false
    }
  }, [postId])

  const open = () => openPost(postId)
  const hasImages = !!post && post.images.length > 0
  // Без фото первое видео встаёт на место фото крупным кадром, остальные — строками
  const bigVideo = !hasImages ? post?.videos[0] : undefined
  const rowVideos = (bigVideo ? post?.videos.slice(1) : post?.videos) ?? []
  const rows = [
    ...rowVideos.map((v) => ({
      key: `v${v.id}`,
      node: <VideoRow video={v} ownerId={post?.ownerId ?? 0} postId={postId} />,
    })),
    ...(post?.tracks ?? []).map((t) => ({ key: `t${t.id}`, node: <TrackRow track={t} queue={post?.tracks ?? []} /> })),
  ]
  const hiddenRows = rows.length - MAX_ROWS
  const hasExtras = !!post && (!!post.article || !!post.poll || rows.length > 0)
  const hasMedia = hasImages || !!bigVideo

  return (
    <div className={cl.postCard} data-testid='post-card'>
      <div className={cl.postCardHead}>
        {state === 'ready' && post ? (
          <>
            <Avatar src={post.avatar} name={post.author} size={38} />
            <span className={cl.postCardWho}>
              <span className={cl.postCardAuthor}>{post.author}</span>
              <span className={cl.postCardDate}>{shortAgo(post.date)}</span>
            </span>
          </>
        ) : (
          <span className={cl.postCardWho}>
            <span className={cl.postCardAuthor}>Пост</span>
            <span className={cl.postCardDate}>{state === 'loading' ? 'Загрузка…' : 'Удалён или недоступен'}</span>
          </span>
        )}
        <button type='button' className={cl.postCardGo} onClick={open} disabled={state === 'gone'}>
          Перейти
        </button>
      </div>
      {post?.text && (
        <div className={cl.postCardText} onClick={open}>
          {post.text}
        </div>
      )}
      {post && hasMedia && (
        <div className={cl.postCardMedia}>
          {hasImages ? (
            // Тот же слайдер или сетка, что в ленте: клик по фото открывает просмотр с описанием поста
            <PostImages
              images={post.images}
              postId={postId}
              ownerId={post.ownerId}
              layout={post.layout}
              className={cl.postCardImages}
            />
          ) : (
            bigVideo && (
              <button
                type='button'
                className={cl.postCardVideo}
                aria-label={bigVideo.title || 'Смотреть видео'}
                onClick={() => openVideo({ ...bigVideo, ownerId: post.ownerId }, postId)}
              >
                {/* #t=0.1 — браузер показывает кадр, а не чёрный экран */}
                <video src={`${bigVideo.src}#t=0.1`} preload='metadata' muted playsInline />
                <span className={cl.postCardVideoPlay}>
                  <PlayIcon />
                </span>
              </button>
            )
          )}
          {/* Время поверх фото, если под ним ничего нет */}
          {!hasExtras && stamp}
        </div>
      )}
      {post && hasExtras && (
        <div className={cl.postCardExtras}>
          {post.article && (
            <button type='button' className={cl.postRow} onClick={open}>
              {post.article.cover ? (
                <img className={cl.postRowThumb} src={imageUrl(post.article.cover, 480)} alt='' loading='lazy' />
              ) : (
                <span className={cl.postRowIcon}>📄</span>
              )}
              <span className={cl.postRowBody}>
                <span className={cl.postRowTitle}>{post.article.title || 'Статья'}</span>
                <span className={cl.postRowSub}>{post.article.excerpt || 'Статья'}</span>
              </span>
            </button>
          )}
          {post.poll && <PollPreview poll={post.poll} onOpen={open} />}
          {rows.slice(0, MAX_ROWS).map((r) => (
            <div key={r.key}>{r.node}</div>
          ))}
          {hiddenRows > 0 && (
            <button type='button' className={cl.postMore} onClick={open}>
              Ещё {attachmentsSummary(rowVideos.length, post.tracks.length, MAX_ROWS)}
            </button>
          )}
        </div>
      )}
      {(!hasMedia || hasExtras) && stamp && <div className={cl.postCardFoot}>{stamp}</div>}
    </div>
  )
}
