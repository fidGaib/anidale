import { ComponentProps, ReactNode, useEffect, useState } from 'react'

import { PostImages } from '@/entities/post'
import { useOpenPost } from '@/features/post-viewer/post-link'
import { client } from '@/shared/api/apollo-client'
import { storageUrl } from '@/shared/config'
import { GET_POST } from '@/shared/graphql/documents/posts'
import { toTimestamp } from '@/shared/lib/time'
import { pickVideoFile } from '@/shared/lib/video-source'

import { Avatar } from './avatar'
import { shortAgo } from './post-link'
import cl from './ui.module.css'

interface PreviewPost {
  author: string
  avatar: string
  date: number
  text: string
  ownerId: number
  /** Фото поста и как автор их разложил: слайдер или сетка, как в ленте. */
  images: NonNullable<ComponentProps<typeof PostImages>['images']>
  layout: 'grid' | 'slider'
  /** Кадр первого видео, если фото нет. */
  video: string
}

/** Что показать в карточке: автор (сообщество, если пост от него), фото (или кадр видео) и начало текста. */
const loadPreview = async (id: number): Promise<PreviewPost | null> => {
  const { data } = await client.query({ query: GET_POST, variables: { id }, fetchPolicy: 'cache-first' })
  const p = data.getPost
  if (!p) return null
  // У репоста без своих фото показываем фото исходного поста (они всегда слайдером)
  const source = p.repostOf
  const own = (p.images ?? []).filter(Boolean)
  const images = own.length > 0 ? own : (source?.images ?? []).filter(Boolean)
  const videos = [...(p.videos ?? []), ...(source?.videos ?? [])].filter(Boolean)
  const firstVideo = videos[0]
  return {
    author: p.community?.name || p.user?.login || 'Пользователь',
    avatar: p.community?.avatar || p.user?.avatar || '',
    date: toTimestamp(p.date),
    text: p.description || source?.description || '',
    ownerId: (own.length > 0 ? p.user?.id : source?.user?.id) ?? 0,
    images,
    layout: own.length > 0 && p.imageLayout === 'grid' ? 'grid' : 'slider',
    video:
      images.length === 0 && firstVideo?.file
        ? storageUrl(pickVideoFile({ file: firstVideo.file, fileAv1: firstVideo.fileAv1 }))
        : '',
  }
}

/**
 * Пост, отправленный в сообщении ссылкой, — карточкой как в мессенджерах: шапка с автором и кнопкой «Перейти»,
 * начало текста и фото во всю ширину. Пост подгружается по id из ссылки, поэтому так выглядят и старые сообщения.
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
  const media = hasImages || !!post?.video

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
      {media ? (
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
            // #t=0.1 — браузер показывает кадр, а не чёрный экран
            <video src={`${post?.video}#t=0.1`} preload='metadata' muted playsInline onClick={open} />
          )}
          {stamp}
        </div>
      ) : (
        stamp && <div className={cl.postCardFoot}>{stamp}</div>
      )}
    </div>
  )
}
