import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { useMusicStore } from '@/features/music/module'
import { client } from '@/shared/api/apollo-client'
import { storageUrl } from '@/shared/config'
import { GET_MESSAGE_MEDIA } from '@/shared/graphql/documents/messages'
import { BLOCK_USER, PROFILE_ACCESS, UNBLOCK_USER } from '@/shared/graphql/documents/privacy'
import { copyText } from '@/shared/lib/clipboard'
import { imageUrl, thumbUrl } from '@/shared/lib/image-source'
import { toOriginal } from '@/shared/lib/original-image'
import { openPhotos } from '@/shared/lib/photo-viewer'
import { formatFileSize, formatLastSeen, formatShort } from '@/shared/lib/time'
import { ContextMenu, ContextMenuItem } from '@/shared/ui/context-menu'
import { Dialog } from '@/shared/ui/dialog'

import { Avatar } from './avatar'
import { useDeleteDialog } from './delete-dialog'
import { CloseIcon } from './icons'
import { attachmentTrack } from './message-bubble'
import { Attachment, useMessagesStore } from './module'
import { toMessage } from './types'
import cl from './ui.module.css'
import { WallpaperPicker } from './wallpaper-picker'

type Tab = 'image' | 'video' | 'audio' | 'file'

const TABS: { id: Tab; label: string }[] = [
  { id: 'image', label: 'Фотографии' },
  { id: 'video', label: 'Видео' },
  { id: 'audio', label: 'Музыка' },
  { id: 'file', label: 'Файлы' },
]

const PAGE = 30

/** Вложение вместе с сообщением, из которого оно. */
interface Item {
  attachment: Attachment
  messageId: number
  senderId: number
  date: number
}

/** «НОЯБРЬ 2026» — заголовок группы фото по месяцам. */
const monthTitle = (timestamp: number) =>
  new Date(timestamp).toLocaleDateString('ru-RU', { month: 'long', year: 'numeric' }).replace(' г.', '').toUpperCase()

/** Вложения диалога вида tab, новые сверху, с подгрузкой старых. */
const useMedia = (userId: number, tab: Tab) => {
  const [items, setItems] = useState<Item[]>([])
  const [loading, setLoading] = useState(false)
  const [more, setMore] = useState(false)
  const [error, setError] = useState('')
  const lastMessage = useRef<number | null>(null)
  const token = useRef(0)

  const load = useCallback(
    async (reset: boolean) => {
      const mine = ++token.current
      setLoading(true)
      setError('')
      try {
        const { data } = await client.query({
          query: GET_MESSAGE_MEDIA,
          variables: { userId, kind: tab, beforeId: reset ? null : lastMessage.current, limit: PAGE },
          fetchPolicy: 'network-only',
        })
        if (mine !== token.current) return
        const messages = (data.getMessageMedia ?? []).map((m) => toMessage(m))
        const found = messages.flatMap((m) =>
          m.attachments
            .filter((a) => a.kind === tab)
            .map((a) => ({ attachment: a, messageId: m.id, senderId: m.senderId, date: m.date })),
        )
        lastMessage.current = messages.length > 0 ? messages[messages.length - 1].id : lastMessage.current
        setItems((prev) => (reset ? found : [...prev, ...found]))
        setMore(messages.length === PAGE)
      } catch (e) {
        if (mine === token.current) setError(e instanceof Error ? e.message : 'Не удалось загрузить')
      } finally {
        if (mine === token.current) setLoading(false)
      }
    },
    [userId, tab],
  )

  useEffect(() => {
    lastMessage.current = null
    setItems([])
    void load(true)
  }, [load])

  return { items, loading, more, error, loadMore: () => void load(false) }
}

const PhotoGrid = ({ items }: { items: Item[] }) => {
  const photos = items.map((i) => ({
    src: imageUrl(i.attachment.file),
    name: i.attachment.name,
    original: toOriginal(i.attachment),
  }))
  // Группы подряд идущих фото одного месяца
  const groups: { title: string; from: number; list: Item[] }[] = []
  items.forEach((item, index) => {
    const title = monthTitle(item.date)
    const last = groups[groups.length - 1]
    if (last && last.title === title) last.list.push(item)
    else groups.push({ title, from: index, list: [item] })
  })
  return (
    <>
      {groups.map((g) => (
        <section key={`${g.title}-${g.from}`}>
          <h4 className={cl.infoMonth}>{g.title}</h4>
          <div className={cl.infoPhotos}>
            {g.list.map((item, i) => (
              <button
                key={item.attachment.id}
                type='button'
                className={cl.infoPhoto}
                aria-label={item.attachment.name || 'Фото'}
                onClick={() => openPhotos(photos, g.from + i)}
              >
                <img src={thumbUrl(item.attachment.thumb, item.attachment.file)} alt='' loading='lazy' />
              </button>
            ))}
          </div>
        </section>
      ))}
    </>
  )
}

const VideoGrid = ({ items }: { items: Item[] }) => {
  const [open, setOpen] = useState<Item | null>(null)
  return (
    <>
      <div className={cl.infoVideos}>
        {items.map((item) => (
          <button
            key={item.attachment.id}
            type='button'
            className={cl.infoVideo}
            title={item.attachment.name}
            onClick={() => setOpen(item)}
          >
            <video src={`${storageUrl(item.attachment.file)}#t=0.1`} preload='metadata' muted playsInline />
            <span className={cl.postCardVideoPlay}>
              <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden='true'>
                <path
                  d='M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z'
                  fill='currentColor'
                />
              </svg>
            </span>
          </button>
        ))}
      </div>
      {open && (
        <Dialog title={open.attachment.name || 'Видео'} width={720} onClose={() => setOpen(null)}>
          <video className={cl.infoVideoPlayer} src={storageUrl(open.attachment.file)} controls autoPlay playsInline />
        </Dialog>
      )}
    </>
  )
}

const MusicList = ({ items }: { items: Item[] }) => {
  const currentId = useMusicStore((s) => (s.isPlaying ? s.currentId : null))
  const playOne = useMusicStore((s) => s.playOne)
  const queue = items.map((i) => attachmentTrack(i.attachment, i.senderId))
  return (
    <div className={cl.infoList}>
      {queue.map((track, index) => (
        <button key={track.id} type='button' className={cl.postRow} onClick={() => playOne(track, queue)}>
          <span className={`${cl.postRowIcon} ${cl.postRowPlay}`}>
            <img src={currentId === track.id ? '/icons/pause.svg' : '/icons/play.svg'} alt='' />
          </span>
          <span className={cl.postRowBody}>
            <span className={cl.postRowTitle}>{track.title}</span>
            <span className={cl.postRowSub}>
              {formatFileSize(items[index].attachment.size)} · {formatShort(items[index].date)}
            </span>
          </span>
        </button>
      ))}
    </div>
  )
}

const FileList = ({ items }: { items: Item[] }) => (
  <div className={cl.infoList}>
    {items.map((item) => (
      <a
        key={item.attachment.id}
        className={cl.postRow}
        href={`${storageUrl(item.attachment.file)}?name=${encodeURIComponent(item.attachment.name)}`}
        download={item.attachment.name}
        target='_blank'
        rel='noreferrer'
      >
        <span className={cl.postRowIcon}>📎</span>
        <span className={cl.postRowBody}>
          <span className={cl.postRowTitle}>{item.attachment.name}</span>
          <span className={cl.postRowSub}>
            {formatFileSize(item.attachment.size)} · {formatShort(item.date)}
          </span>
        </span>
      </a>
    ))}
  </div>
)

const EMPTY: Record<Tab, string> = {
  image: 'В этом диалоге пока нет фотографий',
  video: 'В этом диалоге пока нет видео',
  audio: 'В этом диалоге пока нет музыки',
  file: 'В этом диалоге пока нет файлов',
}

const MediaTabs = ({ userId }: { userId: number }) => {
  const [tab, setTab] = useState<Tab>('image')
  const { items, loading, more, error, loadMore } = useMedia(userId, tab)
  return (
    <div className={cl.infoMedia}>
      <div className={cl.infoTabs} role='tablist'>
        {TABS.map((t) => (
          <button
            key={t.id}
            type='button'
            role='tab'
            aria-selected={tab === t.id}
            className={`${cl.infoTab} ${tab === t.id ? cl.infoTabActive : ''}`}
            onClick={() => setTab(t.id)}
          >
            {t.label}
          </button>
        ))}
      </div>
      {error && <p className={cl.error}>{error}</p>}
      {tab === 'image' && <PhotoGrid items={items} />}
      {tab === 'video' && <VideoGrid items={items} />}
      {tab === 'audio' && <MusicList items={items} />}
      {tab === 'file' && <FileList items={items} />}
      {loading && <p className={cl.hint}>Загрузка…</p>}
      {!loading && !error && items.length === 0 && <p className={cl.hint}>{EMPTY[tab]}</p>}
      {more && !loading && (
        <div className={cl.older}>
          <button type='button' className={cl.postMore} onClick={loadMore}>
            Показать ещё
          </button>
        </div>
      )}
    </div>
  )
}

/** Иконки квадратных кнопок-действий. */
const ActionIcon = ({ name }: { name: 'bell' | 'bellOff' | 'wall' | 'search' | 'more' }) => (
  <svg
    viewBox='0 0 24 24'
    width='24'
    height='24'
    fill='none'
    stroke='currentColor'
    strokeWidth='2'
    strokeLinecap='round'
    strokeLinejoin='round'
    aria-hidden='true'
  >
    {name === 'bell' && <path d='M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15zM10 20.5a2 2 0 0 0 4 0' />}
    {name === 'bellOff' && (
      <>
        <path d='M8.5 5.2A6 6 0 0 1 18 11v4M6 11v5l-1.5 2H17M10 20.5a2 2 0 0 0 4 0' />
        <path d='M3 3l18 18' />
      </>
    )}
    {name === 'wall' && (
      <>
        <rect x='3' y='4' width='18' height='16' rx='4' />
        <path d='m3.5 16 5-5 4 4 3-3 5 5' />
        <circle cx='15.5' cy='8.5' r='1.5' />
      </>
    )}
    {name === 'search' && (
      <>
        <circle cx='11' cy='11' r='6.5' />
        <path d='m20 20-4.2-4.2' />
      </>
    )}
    {name === 'more' && (
      <>
        <circle cx='5.5' cy='12' r='1' fill='currentColor' />
        <circle cx='12' cy='12' r='1' fill='currentColor' />
        <circle cx='18.5' cy='12' r='1' fill='currentColor' />
      </>
    )}
  </svg>
)

interface Props {
  userId: number
  onClose: () => void
  /** Закрыть панель и открыть поиск по сообщениям. */
  onSearch: () => void
  /** Диалог удалён: уйти к списку. */
  onDeleted: () => void
}

/**
 * Панель диалога, как в ВК: открывается по нажатию на шапку на месте переписки (на телефоне — на весь экран).
 * Собеседник, действия (звук, обои, поиск, ещё), логин и вложения диалога по вкладкам.
 */
export const ChatInfo = ({ userId, onClose, onSearch, onDeleted }: Props) => {
  const activeUser = useMessagesStore((s) => s.activeUser)
  const presence = useMessagesStore((s) => s.peerPresence)
  const conversation = useMessagesStore((s) => s.conversations.find((c) => c.user.id === userId))
  const setSettings = useMessagesStore((s) => s.setSettings)
  const { ask, modal } = useDeleteDialog(onDeleted)
  const [view, setView] = useState<'main' | 'wallpaper'>('main')
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const [copied, setCopied] = useState(false)
  const [blockedByMe, setBlockedByMe] = useState<boolean | null>(null)
  const [notice, setNotice] = useState('')

  // Есть ли собеседник в моём чёрном списке: от этого зависит пункт «Заблокировать / Разблокировать»
  useEffect(() => {
    let alive = true
    client
      .query({ query: PROFILE_ACCESS, variables: { id: userId }, fetchPolicy: 'network-only' })
      .then(({ data }) => alive && setBlockedByMe(!!data.getProfileAccess?.blockedByMe))
      .catch(() => alive && setBlockedByMe(null))
    return () => {
      alive = false
    }
  }, [userId])

  // Esc закрывает панель (меню и окна перехватывают его раньше)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || menu) return
      if (view === 'wallpaper') setView('main')
      else onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose, view, menu])

  const login = activeUser?.login ?? ''
  const muted = !!conversation?.muted

  const toggleBlock = async () => {
    if (blockedByMe === null) return
    if (!blockedByMe && !window.confirm(`Заблокировать ${login || 'пользователя'}? Он не сможет вам писать.`)) return
    try {
      await client.mutate({ mutation: blockedByMe ? UNBLOCK_USER : BLOCK_USER, variables: { userId } })
      setBlockedByMe(!blockedByMe)
      setNotice(blockedByMe ? 'Пользователь разблокирован' : 'Пользователь заблокирован')
    } catch (e) {
      setNotice(e instanceof Error ? e.message : 'Не получилось')
    }
  }

  const menuItems: ContextMenuItem[] = [
    {
      label: conversation?.pinned ? 'Открепить в списке' : 'Закрепить в списке',
      hidden: !conversation,
      onClick: () => void setSettings(userId, { pinned: !conversation?.pinned }),
      svg: conversation?.pinned ? '/icons/unpin.svg' : '/icons/pin.svg',
    },
    {
      label: conversation?.archived ? 'Вернуть из архива' : 'В архив',
      hidden: !conversation,
      onClick: () => void setSettings(userId, { archived: !conversation?.archived }),
      svg: conversation?.archived ? '/icons/unarchive.svg' : '/icons/archive.svg',
    },
    {
      label: blockedByMe ? 'Разблокировать' : 'Заблокировать',
      hidden: blockedByMe === null,
      danger: !blockedByMe,
      onClick: () => void toggleBlock(),
      svg: '/icons/report.svg',
    },
    {
      label: 'Удалить диалог',
      danger: true,
      onClick: () => ask({ id: userId, login }),
      svg: '/icons/delete.svg',
    },
  ]

  return (
    <div className={cl.info} role='dialog' aria-label='Информация о диалоге'>
      {modal}
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => setMenu(null)} />}
      <div className={cl.infoBar}>
        {view === 'wallpaper' ? (
          <button type='button' className={cl.infoBack} onClick={() => setView('main')}>
            ‹ Назад
          </button>
        ) : (
          <span />
        )}
        <span className={cl.infoBarTitle}>{view === 'wallpaper' ? 'Обои' : ''}</span>
        <button type='button' className={cl.glassClose} aria-label='Закрыть' title='Закрыть (Esc)' onClick={onClose}>
          <CloseIcon />
        </button>
      </div>
      {view === 'wallpaper' ? (
        <WallpaperPicker />
      ) : (
        <div className={cl.infoScroll}>
          <div className={cl.infoPerson}>
            <Avatar src={activeUser?.avatar ?? ''} name={login} size={96} online={!!presence?.online} />
            <h3 className={cl.infoName}>{login || 'Пользователь'}</h3>
            {presence && (
              <span className={`${cl.status} ${presence.online ? cl.statusOnline : ''}`}>
                {formatLastSeen(presence.online, presence.lastSeenAt, presence.hidden)}
              </span>
            )}
          </div>
          <div className={cl.infoActions}>
            <button
              type='button'
              className={cl.infoAction}
              disabled={!conversation}
              onClick={() => void setSettings(userId, { muted: !muted })}
            >
              <ActionIcon name={muted ? 'bellOff' : 'bell'} />
              <span>{muted ? 'Без звука' : 'Уведомления'}</span>
            </button>
            <button type='button' className={cl.infoAction} onClick={() => setView('wallpaper')}>
              <ActionIcon name='wall' />
              <span>Обои</span>
            </button>
            <button type='button' className={cl.infoAction} onClick={onSearch}>
              <ActionIcon name='search' />
              <span>Поиск</span>
            </button>
            <button
              type='button'
              className={cl.infoAction}
              onClick={(e) => {
                const r = e.currentTarget.getBoundingClientRect()
                setMenu({ x: r.left, y: r.bottom + 4 })
              }}
            >
              <ActionIcon name='more' />
              <span>Ещё</span>
            </button>
          </div>
          {notice && <p className={cl.notice}>{notice}</p>}
          <div className={cl.infoCard}>
            <div className={cl.infoRow}>
              <span className={cl.infoRowBody}>
                <span className={cl.infoRowLabel}>Логин</span>
                <span className={cl.infoRowValue}>@{login || userId}</span>
              </span>
              <button
                type='button'
                className={cl.infoCopy}
                onClick={async () => {
                  const ok = await copyText(`${window.location.origin}/profile/${userId}`)
                  setCopied(ok)
                  if (ok) setTimeout(() => setCopied(false), 1500)
                }}
              >
                {copied ? 'Скопировано' : 'Копировать ссылку'}
              </button>
            </div>
            <Link to={`/profile/${userId}`} className={cl.infoLink}>
              Открыть профиль
            </Link>
          </div>
          <MediaTabs userId={userId} />
        </div>
      )}
    </div>
  )
}
