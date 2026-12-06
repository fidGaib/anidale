import { ReactNode, useEffect, useState } from 'react'

import { useOpenPost } from '@/features/post-viewer/post-link'
import { client } from '@/shared/api/apollo-client'
import { storageUrl } from '@/shared/config'
import { GET_POST } from '@/shared/graphql/documents/posts'
import { imageUrl } from '@/shared/lib/image-source'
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
  image: string
  /** Пропорции картинки (ширина / высота): место под фото занято сразу, лента не прыгает при загрузке. */
  ratio: number
  video: string
}

/** Что показать в карточке: автор (сообщество, если пост от него), первая картинка или кадр видео, начало текста. */
const loadPreview = async (id: number): Promise<PreviewPost | null> => {
  const { data } = await client.query({ query: GET_POST, variables: { id }, fetchPolicy: 'cache-first' })
  const p = data.getPost
  if (!p) return null
  // У репоста без своих картинок показываем картинки исходного поста
  const source = p.repostOf
  const images = [...(p.images ?? []), ...(source?.images ?? [])].filter(Boolean)
  const videos = [...(p.videos ?? []), ...(source?.videos ?? [])].filter(Boolean)
  const firstImage = images[0]
  const firstVideo = videos[0]
  return {
    author: p.community?.name || p.user?.login || 'Пользователь',
    avatar: p.community?.avatar || p.user?.avatar || '',
    date: toTimestamp(p.date),
    text: p.description || source?.description || '',
    image: firstImage ? imageUrl(firstImage.medium || firstImage.high || firstImage.small, 480) : '',
    ratio: firstImage?.width && firstImage.height ? firstImage.width / firstImage.height : 0,
    video:
      !firstImage && firstVideo?.file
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
  const media = post?.image || post?.video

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
        <div
          className={cl.postCardMedia}
          style={post?.image && post.ratio ? { aspectRatio: Math.max(post.ratio, 0.75) } : undefined}
          onClick={open}
        >
          {post?.image ? (
            <img src={post.image} alt='' loading='lazy' />
          ) : (
            // #t=0.1 — браузер показывает кадр, а не чёрный экран
            <video src={`${post?.video}#t=0.1`} preload='metadata' muted playsInline />
          )}
          {stamp}
        </div>
      ) : (
        stamp && <div className={cl.postCardFoot}>{stamp}</div>
      )}
    </div>
  )
}
