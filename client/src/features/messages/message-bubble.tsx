import { ReactNode, useRef } from 'react'
import { Link } from 'react-router-dom'

import { Track, useMusicStore } from '@/features/music/module'
import { storageUrl } from '@/shared/config'
import { imageUrl, thumbUrl } from '@/shared/lib/image-source'
import { toOriginal } from '@/shared/lib/original-image'
import { openPhotos } from '@/shared/lib/photo-viewer'
import { formatDateTime, formatFileSize } from '@/shared/lib/time'
import { OriginalBadge } from '@/shared/ui/original-badge'
import { RichText } from '@/shared/ui/rich-text'

import { LONG_PRESS_MS, albumTileStyle, replyLabel } from './helpers'
import { CheckIcon } from './icons'
import { Attachment, ChatMessage, Reaction, useMessagesStore } from './module'
import { PostCard } from './post-card'
import { findPostLink } from './post-link'
import cl from './ui.module.css'

/** Аудио из сообщения в виде трека для общего плеера. Отрицательный id не пересекается с id треков из раздела музыки. */
export const attachmentTrack = (attachment: Attachment, senderId: number): Track => ({
  id: -attachment.id,
  title: attachment.name.replace(/\.[^.]+$/, '') || attachment.name,
  artist: 'Из сообщения',
  url: storageUrl(attachment.file),
  file: attachment.file,
  size: attachment.size,
  ownerId: senderId,
  ownerLogin: '',
})

const AudioAttachment = ({ attachment, senderId }: { attachment: Attachment; senderId: number }) => {
  const trackId = -attachment.id
  const playing = useMusicStore((s) => s.currentId === trackId && s.isPlaying)
  const playOne = useMusicStore((s) => s.playOne)
  const messages = useMessagesStore((s) => s.messages)
  return (
    <div
      className={cl.audio}
      onClick={() => {
        // Очередь — все аудио открытого чата по порядку, чтобы работали «вперёд/назад» и автопереход
        const queue = messages.flatMap((m) =>
          m.attachments.filter((a) => a.kind === 'audio').map((a) => attachmentTrack(a, m.senderId)),
        )
        playOne(attachmentTrack(attachment, senderId), queue)
      }}
    >
      <img className={cl.audioIcon} src={playing ? '/icons/pause.svg' : '/icons/play.svg'} alt='' />
      <span className={cl.fileName}>{attachment.name}</span>
      <span className={cl.fileSize}>{formatFileSize(attachment.size)}</span>
    </div>
  )
}

interface BubbleProps {
  message: ChatMessage
  mine: boolean
  /** Моё сообщение, которое собеседник уже прочитал. */
  read: boolean
  /** Включён режим выбора: клик по сообщению отмечает его. */
  selecting: boolean
  selected: boolean
  onToggle: () => void
  pinned: boolean
  myId: number
  /** Логин собеседника: подпись автора цитаты, когда это не вы. */
  peerLogin: string
  /** Прокрутить к сообщению по клику на цитату. */
  onJump: (id: number) => void
  /** Открыть меню действий в точке экрана (правая кнопка мыши или долгое нажатие). */
  onMenu: (x: number, y: number) => void
  /** Нажали на реакцию под сообщением: поставить такую же или снять свою. */
  onReact: (emoji: string) => void
  /** Первое и последнее сообщение в группе подряд идущих от одного автора: от них зависят скругления и отступы. */
  groupStart?: boolean
  groupEnd?: boolean
  /** Аватар собеседника слева от пузыря; null — пустое место того же размера (середина группы). */
  avatar?: ReactNode
}

/** Время внутри пузыря: «17:54». Полная дата — во всплывающей подсказке. */
const clock = (timestamp: number) =>
  timestamp ? new Date(timestamp).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' }) : ''

/** Реакции под сообщением, сгруппированные по эмодзи: сколько и есть ли моя. */
const groupReactions = (reactions: Reaction[], myId: number) => {
  const groups = new Map<string, { emoji: string; count: number; mine: boolean }>()
  for (const r of reactions) {
    const group = groups.get(r.emoji) ?? { emoji: r.emoji, count: 0, mine: false }
    group.count += 1
    group.mine = group.mine || r.userId === myId
    groups.set(r.emoji, group)
  }
  return [...groups.values()]
}

export const MessageBubble = ({
  message,
  mine,
  read,
  selecting,
  selected,
  onToggle,
  pinned,
  myId,
  peerLogin,
  onJump,
  onMenu,
  onReact,
  groupStart = true,
  groupEnd = true,
  avatar,
}: BubbleProps) => {
  const images = message.attachments.filter((a) => a.kind === 'image')
  const others = message.attachments.filter((a) => a.kind !== 'image')
  const replyId = message.replyTo?.id ?? 0
  // На телефоне правой кнопки нет: меню открывается долгим нажатием
  const pressTimer = useRef<number | undefined>(undefined)
  const cancelPress = () => window.clearTimeout(pressTimer.current)
  const hasReactions = message.reactions.length > 0
  // Ссылка на пост рисуется карточкой; если кроме ссылки ничего нет, сам текст не показываем
  const postLink = findPostLink(message.text)
  const postOnly = !!postLink?.only
  const text = postOnly ? '' : message.text
  // Где стоит время. С текстом — в конце последней строки (невидимая копия в тексте держит ему место);
  // сообщение заканчивается фото — плашкой поверх картинки; иначе — отдельной строкой (с реакциями)
  const stampMode =
    postOnly && !hasReactions
      ? 'post'
      : text && !postLink && !hasReactions
      ? 'inline'
      : !message.text && !hasReactions && others.length === 0 && images.length > 0
      ? 'media'
      : hasReactions
      ? 'row'
      : 'block'
  // Только фото без подписи, цитаты и пересылки — карточка без рамки пузыря
  const mediaCard =
    images.length > 0 &&
    others.length === 0 &&
    !message.text &&
    !hasReactions &&
    !message.replyToId &&
    !message.forwardedFrom
  const stampBody = (
    <>
      {pinned && <img className={cl.stampPin} src='/icons/pin.svg' alt='Закреплено' />}
      {message.editedAt ? <span>изм.</span> : null}
      <span>{clock(message.date)}</span>
      {mine && (
        <span title={read ? 'Прочитано' : 'Доставлено'} className={`${cl.check} ${read ? cl.checkRead : ''}`}>
          <CheckIcon double={read} />
        </span>
      )}
    </>
  )
  const stampClass = {
    inline: cl.stampFloat,
    media: cl.stampOnMedia,
    post: cl.stampOnMedia,
    row: cl.stampInRow,
    block: '',
  }[stampMode]
  const stamp = (
    <div className={`${cl.stamp} ${stampClass}`} title={formatDateTime(message.date)}>
      {stampBody}
    </div>
  )
  return (
    <div
      className={[
        cl.row,
        mine ? cl.rowMine : '',
        groupStart ? cl.rowGroupStart : '',
        groupEnd ? cl.rowGroupEnd : '',
        selecting ? cl.rowSelecting : '',
        selected ? cl.rowSelected : '',
      ].join(' ')}
      id={`msg-${message.id}`}
      data-testid='message'
      data-group={groupStart && groupEnd ? 'single' : groupStart ? 'start' : groupEnd ? 'end' : 'middle'}
      onClick={selecting ? onToggle : undefined}
    >
      {selecting && <input type='checkbox' className={cl.selectBox} checked={selected} readOnly />}
      {avatar !== undefined && <span className={cl.rowAvatar}>{avatar}</span>}
      <div
        className={`${cl.bubble} ${mine ? cl.bubbleMine : ''} ${mediaCard ? cl.bubbleMedia : ''} ${
          postOnly && !message.replyToId && !message.forwardedFrom ? cl.bubblePost : ''
        }`}
        onContextMenu={(e) => {
          e.preventDefault()
          if (!selecting) onMenu(e.clientX, e.clientY)
        }}
        onTouchStart={(e) => {
          if (selecting) return
          const touch = e.touches[0]
          pressTimer.current = window.setTimeout(() => onMenu(touch.clientX, touch.clientY), LONG_PRESS_MS)
        }}
        onTouchEnd={cancelPress}
        onTouchMove={cancelPress}
        onTouchCancel={cancelPress}
      >
        {message.replyToId > 0 &&
          (message.replyTo ? (
            <div className={cl.quote} title='Перейти к сообщению' onClick={() => onJump(replyId)}>
              <div className={cl.quoteAuthor}>
                {message.replyTo.senderId === myId ? 'Вы' : peerLogin || 'Собеседник'}
              </div>
              <div className={cl.quoteText}>{replyLabel(message.replyTo)}</div>
            </div>
          ) : (
            <div className={`${cl.quote} ${cl.quoteGone}`}>Сообщение удалено</div>
          ))}
        {message.forwardedFrom && (
          <div className={cl.forwarded}>
            ↪ Переслано от{' '}
            {message.forwardedFromId ? (
              <Link to={`/profile/${message.forwardedFromId}`}>{message.forwardedFrom}</Link>
            ) : (
              message.forwardedFrom
            )}
          </div>
        )}
        {images.length > 0 && (
          <div className={`${cl.images} ${images.length === 1 ? cl.imagesSingle : ''}`}>
            {images.map((a, index) => (
              <a
                key={a.id}
                className={cl.imageLink}
                style={albumTileStyle(images.length, index, a.width, a.height)}
                href={a.original ? storageUrl(a.original) : `${storageUrl(a.file)}.webp`}
                target='_blank'
                rel='noreferrer'
                onClick={(e) => {
                  // Просмотр: все фото сообщения, листание стрелками
                  e.preventDefault()
                  openPhotos(
                    images.map((img) => ({ src: imageUrl(img.file), name: img.name, original: toOriginal(img) })),
                    index,
                  )
                }}
              >
                <OriginalBadge original={toOriginal(a)} />
                <img className={cl.image} src={thumbUrl(a.thumb, a.file)} alt={a.name} loading='lazy' />
              </a>
            ))}
          </div>
        )}
        {others.map((a) =>
          a.kind === 'audio' ? (
            <AudioAttachment key={a.id} attachment={a} senderId={message.senderId} />
          ) : a.kind === 'video' ? (
            // Видео — встроенный плеер; файл отдаёт сервер (расшифровка на лету, с перемоткой через Range)
            <video
              key={a.id}
              className={cl.video}
              src={storageUrl(a.file)}
              controls
              playsInline
              preload='metadata'
              onClick={(e) => e.stopPropagation()}
            />
          ) : (
            <a
              key={a.id}
              className={cl.file}
              href={`${storageUrl(a.file)}?name=${encodeURIComponent(a.name)}`}
              download={a.name}
              target='_blank'
              rel='noreferrer'
            >
              <span className={cl.fileIcon}>📎</span>
              <span className={cl.fileName}>{a.name}</span>
              <span className={cl.fileSize}>{formatFileSize(a.size)}</span>
            </a>
          ),
        )}
        {text && (
          <div className={cl.text}>
            <RichText text={text} />
            {stampMode === 'inline' && (
              <span className={cl.stampSpacer} aria-hidden='true'>
                {stampBody}
              </span>
            )}
          </div>
        )}
        {postLink && <PostCard postId={postLink.postId} stamp={stampMode === 'post' ? stamp : undefined} />}
        {message.reactions.length > 0 && (
          <div className={cl.reactions}>
            {groupReactions(message.reactions, myId).map((g) => (
              <span
                key={g.emoji}
                className={`${cl.reaction} ${g.mine ? cl.reactionMine : ''}`}
                title={g.mine ? 'Убрать реакцию' : 'Поставить такую же'}
                onClick={(e) => {
                  e.stopPropagation()
                  onReact(g.emoji)
                }}
              >
                {g.emoji} {g.count > 1 ? g.count : ''}
              </span>
            ))}
            {stamp}
          </div>
        )}
        {stampMode !== 'row' && stampMode !== 'post' && stamp}
      </div>
    </div>
  )
}
