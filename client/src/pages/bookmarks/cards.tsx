import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { articleImageUrl } from '@/entities/article'
import { CommunityAvatar } from '@/entities/community'
import { postLink, useOpenPost } from '@/features/post-viewer'
import { Post } from '@/features/profile'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { copyText } from '@/shared/lib/clipboard'
import { thumbUrl } from '@/shared/lib/image-source'
import { formatDateTime } from '@/shared/lib/time'
import { VideoTile } from '@/shared/ui/video-tile'

import { SavedPhoto, SavedVideo } from './model'
import cl from './ui.module.css'

/* ---------- Меню «…» ---------- */

export interface MenuItem {
  label: string
  onClick: () => void
  danger?: boolean
}

/** Кнопка «…» с действиями над закладкой. Закрывается кликом мимо и Escape. */
export const MoreMenu = ({ items, className = '' }: { items: MenuItem[]; className?: string }) => {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  return (
    <div className={`${cl.more} ${open ? cl.moreOpen : ''} ${className}`} ref={ref}>
      <button
        type='button'
        className={cl.moreBtn}
        aria-label='Действия с закладкой'
        aria-haspopup='menu'
        aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation()
          setOpen((v) => !v)
        }}
      >
        <svg viewBox='0 0 24 24' width='20' height='20' aria-hidden>
          <circle cx='5' cy='12' r='2' fill='currentColor' />
          <circle cx='12' cy='12' r='2' fill='currentColor' />
          <circle cx='19' cy='12' r='2' fill='currentColor' />
        </svg>
      </button>
      {open && (
        <ul className={`playground ${cl.moreList}`} role='menu'>
          {items.map((item) => (
            <li key={item.label}>
              <button
                type='button'
                role='menuitem'
                className={`${cl.moreItem} ${item.danger ? cl.moreDanger : ''}`}
                onClick={(e) => {
                  e.stopPropagation()
                  setOpen(false)
                  item.onClick()
                }}
              >
                {item.label}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/* ---------- Аватар с буквой вместо пустой картинки ---------- */

const UserAvatar = ({ login, avatar, size = 40 }: { login: string; avatar: string; size?: number }) => {
  const src = useSrcAvatar(avatar)
  const [broken, setBroken] = useState(false)
  return (
    <span className={cl.avatar} style={{ width: size, height: size, fontSize: size * 0.42 }} aria-hidden>
      {src && !broken ? (
        <img src={src} alt='' onError={() => setBroken(true)} />
      ) : (
        login.trim().charAt(0).toUpperCase() || '?'
      )}
    </span>
  )
}

/* ---------- Запись и статья ---------- */

const plural = (n: number, one: string, few: string, many: string) => {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return one
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few
  return many
}

interface PostCardProps {
  post: Post
  onRemove: (post: Post) => void
  onNotice: (text: string) => void
}

/**
 * Карточка сохранённой записи, как в закладках ВК: автор или сообщество, дата, текст в несколько строк
 * и превью вложения справа. Клик открывает запись целиком (лайки, комментарии, медиа) окном поверх страницы.
 */
export const PostCard = ({ post, onRemove, onNotice }: PostCardProps) => {
  const openPost = useOpenPost()
  const navigate = useNavigate()
  const article = post.article
  const sourceImages = post.images.length ? post.images : post.repostOf?.images ?? []
  const sourceVideos = post.videos.length ? post.videos : post.repostOf?.videos ?? []
  const cover = article?.cover
    ? articleImageUrl(article.cover)
    : sourceImages[0]
    ? thumbUrl(sourceImages[0].small, sourceImages[0].medium)
    : ''
  const text = article ? article.excerpt : post.description || post.repostOf?.description || ''
  const media = sourceImages.length + sourceVideos.length
  const tracks = post.music?.length ?? 0

  const open = () => (article ? navigate(`/article/${article.id}`) : openPost(post.id))

  const attachments = [
    sourceImages.length > 1 && `${sourceImages.length} фото`,
    sourceVideos.length > 0 && `${sourceVideos.length} видео`,
    tracks > 0 && `${tracks} ${plural(tracks, 'трек', 'трека', 'треков')}`,
    post.repostOf && 'репост',
  ].filter(Boolean)

  return (
    <article className={cl.card} data-testid='bookmark-card'>
      <header className={cl.cardHead}>
        {post.community ? (
          <Link to={`/community/${post.community.id}`} className={cl.author} tabIndex={-1} aria-hidden>
            <CommunityAvatar name={post.community.name} avatar={post.community.avatar} size={40} />
          </Link>
        ) : (
          <Link to={`/profile/${post.user.id}`} className={cl.author} tabIndex={-1} aria-hidden>
            <UserAvatar login={post.user.login} avatar={post.user.avatar} />
          </Link>
        )}
        <div className={cl.cardWho}>
          {post.community ? (
            <Link to={`/community/${post.community.id}`} className={cl.name}>
              {post.community.name}
            </Link>
          ) : (
            <Link to={`/profile/${post.user.id}`} className={cl.name}>
              {post.user.login}
            </Link>
          )}
          <span className={cl.meta}>
            {article ? 'Статья · ' : ''}
            {formatDateTime(Number(post.date) || 0)}
          </span>
        </div>
        <MoreMenu
          items={[
            { label: article ? 'Открыть статью' : 'Открыть запись', onClick: open },
            {
              label: 'Скопировать ссылку',
              onClick: () =>
                void copyText(article ? `${window.location.origin}/article/${article.id}` : postLink(post.id)).then(
                  (ok) => onNotice(ok ? 'Ссылка скопирована' : 'Не удалось скопировать ссылку'),
                ),
            },
            { label: 'Убрать из закладок', danger: true, onClick: () => onRemove(post) },
          ]}
        />
      </header>

      <button type='button' className={cl.cardBody} onClick={open}>
        <span className={cl.cardText}>
          {article && <span className={cl.articleTitle}>{article.title}</span>}
          {text ? (
            <span className={cl.excerpt}>{text}</span>
          ) : !article && media === 0 ? (
            <span className={cl.muted}>Запись без текста</span>
          ) : null}
          {attachments.length > 0 && <span className={cl.attachments}>{attachments.join(' · ')}</span>}
        </span>
        {cover ? (
          <span className={cl.thumb}>
            <img src={cover} alt='' loading='lazy' />
            {media > 1 && <span className={cl.thumbCount}>{media}</span>}
          </span>
        ) : sourceVideos.length > 0 ? (
          <span className={`${cl.thumb} ${cl.thumbVideo}`} aria-hidden>
            <svg viewBox='0 0 24 24' width='28' height='28'>
              <path
                d='M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z'
                fill='currentColor'
              />
            </svg>
          </span>
        ) : null}
      </button>

      {!article && (
        <footer className={cl.cardFoot}>
          <span title='Нравится'>♥ {post.likesCount}</span>
          <span title='Комментарии'>
            {post.commentsCount} {plural(post.commentsCount, 'комментарий', 'комментария', 'комментариев')}
          </span>
        </footer>
      )}
    </article>
  )
}

/* ---------- Фото ---------- */

interface PhotoTileProps {
  photo: SavedPhoto
  onOpen: () => void
  onRemove: (photo: SavedPhoto) => void
}

export const PhotoTile = ({ photo, onOpen, onRemove }: PhotoTileProps) => {
  const openPost = useOpenPost()
  const navigate = useNavigate()
  const src = thumbUrl(photo.small, photo.medium)
  const items: MenuItem[] = [
    ...(photo.postId ? [{ label: 'Открыть запись', onClick: () => openPost(photo.postId as number) }] : []),
    { label: 'Страница автора', onClick: () => navigate(`/profile/${photo.ownerId}`) },
    { label: 'Убрать из закладок', danger: true, onClick: () => onRemove(photo) },
  ]
  return (
    <div className={cl.photo} data-testid='bookmark-photo'>
      <button type='button' className={cl.photoOpen} onClick={onOpen} title='Открыть фото'>
        <img src={src} alt='Сохранённое фото' loading='lazy' />
      </button>
      {photo.source === 'POST' && <span className={cl.badge}>из записи</span>}
      <MoreMenu items={items} className={cl.photoMenu} />
    </div>
  )
}

/* ---------- Видео ---------- */

interface VideoCardProps {
  video: SavedVideo
  onOpen: () => void
  onRemove: (video: SavedVideo) => void
}

export const VideoCard = ({ video, onOpen, onRemove }: VideoCardProps) => {
  const openPost = useOpenPost()
  const items: MenuItem[] = [
    ...(video.postId ? [{ label: 'Открыть запись', onClick: () => openPost(video.postId as number) }] : []),
    { label: 'Убрать из закладок', danger: true, onClick: () => onRemove(video) },
  ]
  return (
    <div className={cl.video} data-testid='bookmark-video'>
      <VideoTile className={cl.videoTile} file={video.file} fileAv1={video.fileAv1} hls={video.hls} onOpen={onOpen} />
      <div className={cl.videoInfo}>
        <div className={cl.videoText}>
          <button type='button' className={cl.videoTitle} onClick={onOpen}>
            {video.title || 'Без названия'}
          </button>
          <span className={cl.meta}>
            <Link to={`/profile/${video.user.id}`} className={cl.metaLink}>
              {video.user.login}
            </Link>
            {video.savedAt ? ` · ${formatDateTime(video.savedAt)}` : ''}
          </span>
        </div>
        <MoreMenu items={items} />
      </div>
    </div>
  )
}
