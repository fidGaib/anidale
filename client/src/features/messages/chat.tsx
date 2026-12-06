import { Fragment, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { ReportDialog } from '@/features/report'
import { useSocket } from '@/shared/hooks/useSocket'
import { copyText } from '@/shared/lib/clipboard'
import { useDarkModeStore } from '@/shared/lib/theme'
import { dayKey, formatDateTime, formatDay, formatLastSeen } from '@/shared/lib/time'
import ButtonUI from '@/shared/ui/button'
import { ContextMenu, ContextMenuItem } from '@/shared/ui/context-menu'

import { Avatar } from './avatar'
import { ChatInfo } from './chat-info'
import { PinnedBar, ReactionBar, SearchPanel } from './chat-parts'
import { Composer } from './composer'
import { useDeleteDialog } from './delete-dialog'
import { ForwardModal } from './forward-modal'
import { BackIcon, ChevronDownIcon, SearchIcon } from './icons'
import { MessageBubble } from './message-bubble'
import { ChatMessage, useMessagesStore } from './module'
import cl from './ui.module.css'
import { effectiveWall, useWallpaperStore } from './wallpaper'

/** Сообщения одного автора подряд с перерывом меньше этого склеиваются в группу. */
const GROUP_GAP_MS = 5 * 60_000

/** Можно ли приклеить сообщение b к предыдущему a в одну группу. */
const sameGroup = (a: ChatMessage | undefined, b: ChatMessage | undefined, firstUnreadId: number) =>
  !!a &&
  !!b &&
  a.senderId === b.senderId &&
  dayKey(a.date) === dayKey(b.date) &&
  b.date - a.date < GROUP_GAP_MS &&
  b.id !== firstUnreadId

/** Открытый диалог: шапка, история с подгрузкой и поле ввода. */
export const Chat = ({ userId }: { userId: number }) => {
  const myId = useRefreshStore((s) => s.refreshData.id) ?? 0
  const openChat = useMessagesStore((s) => s.openChat)
  const closeChat = useMessagesStore((s) => s.closeChat)
  const loadOlder = useMessagesStore((s) => s.loadOlder)
  const messages = useMessagesStore((s) => s.messages)
  const activeUser = useMessagesStore((s) => s.activeUser)
  const hasMore = useMessagesStore((s) => s.hasMore)
  const loading = useMessagesStore((s) => s.loading)
  const error = useMessagesStore((s) => s.error)
  const pinnedList = useMessagesStore((s) => s.pinnedList)
  const react = useMessagesStore((s) => s.react)
  const jumpTo = useMessagesStore((s) => s.jumpTo)
  const backToLatest = useMessagesStore((s) => s.backToLatest)
  const detached = useMessagesStore((s) => s.detached)
  const missedWhileDetached = useMessagesStore((s) => s.missedWhileDetached)
  const firstUnreadId = useMessagesStore((s) => s.firstUnreadId)
  const peerPresence = useMessagesStore((s) => s.peerPresence)
  const peerRead = useMessagesStore((s) => s.peerRead)
  const peerTyping = useMessagesStore((s) => s.peerTyping)
  const notice = useMessagesStore((s) => s.notice)
  const startEdit = useMessagesStore((s) => s.startEdit)
  const startReply = useMessagesStore((s) => s.startReply)
  const deleteMessage = useMessagesStore((s) => s.deleteMessage)
  const pinMessage = useMessagesStore((s) => s.pinMessage)
  const selection = useMessagesStore((s) => s.selection)
  const toggleSelect = useMessagesStore((s) => s.toggleSelect)
  const clearSelection = useMessagesStore((s) => s.clearSelection)
  const deleteMessages = useMessagesStore((s) => s.deleteMessages)
  const navigate = useNavigate()
  const theme = useDarkModeStore((s) => s.theme)
  const wall = useWallpaperStore((s) => effectiveWall(s.wall, s.image))
  const wallImage = useWallpaperStore((s) => s.image)
  // Панель диалога (по нажатию на шапку): собеседник, действия, обои, вложения
  const [infoOpen, setInfoOpen] = useState(false)
  const { modal } = useDeleteDialog(() => navigate('/messages'))
  // Меню действий над сообщением и окно пересылки
  const [menu, setMenu] = useState<{ x: number; y: number; message: ChatMessage } | null>(null)
  const [forwardIds, setForwardIds] = useState<number[] | null>(null)
  const [searchOpen, setSearchOpen] = useState(false)
  // Сколько новых сообщений пришло, пока список прокручен вверх
  const [unseen, setUnseen] = useState(0)
  const [farFromBottom, setFarFromBottom] = useState(false)
  const { socket, isConnected } = useSocket()
  // Раз в полминуты пересчитываем «был(а) N мин. назад»
  const [, setTick] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setTick((x) => x + 1), 30_000)
    return () => clearInterval(t)
  }, [])
  const closeMenu = useCallback(() => setMenu(null), [])
  const [reportId, setReportId] = useState<number | null>(null)
  const isPinned = (id: number) => pinnedList.some((m) => m.id === id)

  const menuItems: ContextMenuItem[] = menu
    ? [
        { label: 'Ответить', onClick: () => startReply(menu.message), svg: '/icons/reply.svg' },
        {
          label: 'Копировать текст',
          hidden: !menu.message.text,
          onClick: () => void copyText(menu.message.text),
          svg: '/icons/copy (2).svg',
        },
        {
          label: 'Редактировать',
          hidden: menu.message.senderId !== myId,
          onClick: () => startEdit(menu.message),
          svg: '/icons/edit.svg',
        },
        { label: 'Переслать', onClick: () => setForwardIds([menu.message.id]), svg: '/icons/forward.svg' },
        { label: 'Выбрать', onClick: () => toggleSelect(menu.message.id), svg: '/icons/select.svg' },
        {
          label: isPinned(menu.message.id) ? 'Открепить' : 'Закрепить',
          onClick: () => void pinMessage(menu.message.id, !isPinned(menu.message.id)),
          svg: isPinned(menu.message.id) ? '/icons/unpin.svg' : '/icons/pin.svg',
        },
        {
          label: 'Пожаловаться',
          hidden: menu.message.senderId === myId,
          onClick: () => setReportId(menu.message.id),
          svg: '/icons/report.svg',
        },
        {
          label: 'Удалить у меня',
          danger: true,
          onClick: () => void deleteMessage(menu.message.id, false),
          svg: '/icons/delete.svg',
        },
        {
          label: 'Удалить у всех',
          danger: true,
          // Стереть у обоих можно только своё сообщение
          hidden: menu.message.senderId !== myId,
          onClick: () => {
            if (window.confirm('Удалить сообщение у всех? Это нельзя отменить.')) {
              void deleteMessage(menu.message.id, true)
            }
          },
          svg: '/icons/delete.svg',
        },
      ]
    : []

  // «Удалить у всех» доступно, только если все выбранные сообщения мои
  const allMineSelected = !!selection && selection.every((id) => messages.find((m) => m.id === id)?.senderId === myId)

  // Esc выходит из режима выбора
  useEffect(() => {
    if (!selection) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && clearSelection()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [selection, clearSelection])

  const scroller = useRef<HTMLDivElement>(null)
  /** Прокрутка к сообщению; если оно не загружено, подгружается кусок истории вокруг него. */
  const scrollToMessage = async (id: number) => {
    stickToBottom.current = false
    const wasLoaded = useMessagesStore.getState().messages.some((m) => m.id === id)
    if (!wasLoaded && !(await jumpTo(id))) return
    // Дожидаемся отрисовки подгруженного окна
    setTimeout(
      () => {
        const el = document.getElementById(`msg-${id}`)
        el?.scrollIntoView({ block: 'center', behavior: wasLoaded ? 'smooth' : 'auto' })
        // Короткая подсветка найденного сообщения
        el?.classList.add(cl.flash)
        setTimeout(() => el?.classList.remove(cl.flash), 1600)
      },
      wasLoaded ? 0 : 60,
    )
  }

  // Шапка и поле ввода плавают поверх ленты: их высоту отдаём CSS-переменными --top-h и --bottom-h,
  // чтобы лента получила такие же отступы и сообщения уходили под стекло при прокрутке
  const box = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLDivElement>(null)
  const bottom = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const root = box.current
    if (!root || !top.current || !bottom.current) return
    const measure = () => {
      root.style.setProperty('--top-h', `${top.current?.offsetHeight ?? 0}px`)
      root.style.setProperty('--bottom-h', `${bottom.current?.offsetHeight ?? 0}px`)
      // Поле ввода выросло (ответ, вложения): лента у нижнего края остаётся прижатой к нему
      const el = scroller.current
      if (el && stickToBottom.current) el.scrollTop = el.scrollHeight
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(top.current)
    observer.observe(bottom.current)
    return () => observer.disconnect()
  }, [])

  // Запоминаем высоту перед подгрузкой старых сообщений, чтобы список не «прыгал»
  const olderFrom = useRef<number | null>(null)
  const stickToBottom = useRef(true)

  useEffect(() => {
    stickToBottom.current = true
    setUnseen(0)
    setSearchOpen(false)
    setInfoOpen(false)
    void openChat(userId)
    return () => closeChat()
  }, [userId, openChat, closeChat])

  // Подписка на «в сети» собеседника; после переподключения сокета подписываемся заново
  useEffect(() => {
    if (!socket || !isConnected) return
    socket.emit('watch', { userId })
    return () => {
      socket.emit('watch', { userId: null })
    }
  }, [socket, isConnected, userId])

  // Есть непрочитанные: показываем историю с первого из них
  useEffect(() => {
    if (firstUnreadId <= 0) return
    stickToBottom.current = false
    const t = setTimeout(() => document.getElementById('unread-sep')?.scrollIntoView({ block: 'start' }), 0)
    return () => clearTimeout(t)
  }, [firstUnreadId])

  useLayoutEffect(() => {
    const el = scroller.current
    if (!el) return
    if (olderFrom.current !== null) {
      el.scrollTop = el.scrollHeight - olderFrom.current
      olderFrom.current = null
    } else if (stickToBottom.current) {
      el.scrollTop = el.scrollHeight
    }
  }, [messages])

  const lastId = messages.length > 0 ? messages[messages.length - 1].id : 0
  const lastIsMine = messages.length > 0 && messages[messages.length - 1].senderId === myId
  const prevLastId = useRef(0)
  useEffect(() => {
    // Пришло чужое сообщение, а мы смотрим старую историю: считаем непрочитанное для кнопки «вниз»
    if (lastId > prevLastId.current && prevLastId.current !== 0 && !lastIsMine && !stickToBottom.current && !detached) {
      setUnseen((n) => n + 1)
    }
    prevLastId.current = lastId
  }, [lastId, lastIsMine, detached])
  useEffect(() => {
    // Своё новое сообщение всегда показываем целиком
    if (lastIsMine) stickToBottom.current = true
  }, [lastIsMine, messages.length])

  const onScroll = () => {
    const el = scroller.current
    if (!el) return
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight
    stickToBottom.current = distance < 80
    setFarFromBottom(distance > 300)
    if (distance < 80) setUnseen(0)
  }

  const goDown = () => {
    if (detached) {
      stickToBottom.current = true
      void backToLatest()
      return
    }
    const el = scroller.current
    if (el) el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
    setUnseen(0)
  }

  /** Копирует выбранные сообщения: «Автор, дата» и текст, в порядке переписки. */
  const copySelected = async () => {
    if (!selection) return
    const text = messages
      .filter((m) => selection.includes(m.id) && m.text)
      .map(
        (m) =>
          `${m.senderId === myId ? 'Вы' : activeUser?.login ?? 'Собеседник'}, ${formatDateTime(m.date)}\n${m.text}`,
      )
      .join('\n\n')
    if (text) await copyText(text)
    clearSelection()
  }

  const older = async () => {
    olderFrom.current = scroller.current ? scroller.current.scrollHeight - scroller.current.scrollTop : null
    stickToBottom.current = false
    await loadOlder()
  }

  return (
    <div
      className={`${cl.chatBox} ${cl.wall}`}
      data-theme={theme === 'dark' ? 'dark' : 'light'}
      data-wall={wall}
      style={wall === 'custom' ? { backgroundImage: `url(${wallImage})` } : undefined}
      ref={box}
    >
      {infoOpen && (
        <ChatInfo
          userId={userId}
          onClose={() => setInfoOpen(false)}
          onSearch={() => {
            setInfoOpen(false)
            setSearchOpen(true)
          }}
          onDeleted={() => navigate('/messages')}
        />
      )}
      {modal}
      {reportId != null && (
        <ReportDialog
          title='Пожаловаться на сообщение'
          target={{ type: 'message', id: reportId }}
          onClose={() => setReportId(null)}
        />
      )}
      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          items={menuItems}
          onClose={closeMenu}
          header={
            <ReactionBar
              current={menu.message.reactions.find((x) => x.userId === myId)?.emoji}
              onPick={(emoji) => {
                closeMenu()
                void react(menu.message.id, emoji)
              }}
            />
          }
        />
      )}
      {forwardIds !== null && <ForwardModal messageIds={forwardIds} onClose={() => setForwardIds(null)} />}
      <div className={cl.chatTop} ref={top}>
        <div className={cl.chatHead}>
          <Link to='/messages' className={cl.back} title='К диалогам' aria-label='К диалогам'>
            <BackIcon />
          </Link>
          {activeUser && (
            <button
              type='button'
              className={cl.chatUser}
              title='Информация о диалоге'
              onClick={() => setInfoOpen(true)}
            >
              <Avatar src={activeUser.avatar} name={activeUser.login} size={40} online={!!peerPresence?.online} />
              <span className={cl.userInfo}>
                <span className={cl.login}>{activeUser.login || 'Пользователь'}</span>
                {peerTyping ? (
                  <span className={cl.typing}>печатает…</span>
                ) : (
                  peerPresence && (
                    <span className={`${cl.status} ${peerPresence.online ? cl.statusOnline : ''}`}>
                      {formatLastSeen(peerPresence.online, peerPresence.lastSeenAt, peerPresence.hidden)}
                    </span>
                  )
                )}
              </span>
            </button>
          )}
          <span className={cl.spacer} />
          <button
            type='button'
            className={cl.iconButton}
            title='Поиск по сообщениям'
            aria-label='Поиск по сообщениям'
            onClick={() => setSearchOpen((open) => !open)}
          >
            <SearchIcon />
          </button>
          {/* <ButtonUI onClick={() => ask({ id: userId, login: activeUser?.login ?? '' })}>Удалить диалог</ButtonUI> */}
        </div>
        {searchOpen && (
          <SearchPanel
            userId={userId}
            myId={myId}
            peerLogin={activeUser?.login ?? ''}
            onPick={(id) => void scrollToMessage(id)}
            onClose={() => setSearchOpen(false)}
          />
        )}
        <PinnedBar
          pinned={pinnedList}
          myId={myId}
          peerLogin={activeUser?.login ?? ''}
          onGo={(id) => void scrollToMessage(id)}
          onUnpin={(id) => void pinMessage(id, false)}
        />
      </div>
      <div className={cl.history} ref={scroller} onScroll={onScroll}>
        {hasMore && (
          <div className={cl.older}>
            <ButtonUI disabled={loading} onClick={() => void older()}>
              {loading ? 'Загрузка…' : 'Показать более ранние'}
            </ButtonUI>
          </div>
        )}
        {loading && messages.length === 0 && <p className={cl.hint}>Загрузка…</p>}
        {!loading && messages.length === 0 && !error && (
          <div className={cl.historyEmpty}>
            {activeUser && <Avatar src={activeUser.avatar} name={activeUser.login} size={72} />}
            <p>Сообщений пока нет. Напишите первым</p>
          </div>
        )}
        {messages.map((m, index) => {
          const mine = m.senderId === myId
          const groupStart = !sameGroup(messages[index - 1], m, firstUnreadId)
          const groupEnd = !sameGroup(m, messages[index + 1], firstUnreadId)
          return (
            <Fragment key={m.id}>
              {(index === 0 || dayKey(messages[index - 1].date) !== dayKey(m.date)) && (
                <div className={cl.daySep}>
                  <span>{formatDay(m.date)}</span>
                </div>
              )}
              {m.id === firstUnreadId && (
                <div className={cl.unreadSep} id='unread-sep'>
                  Новые сообщения
                </div>
              )}
              <MessageBubble
                message={m}
                mine={mine}
                groupStart={groupStart}
                groupEnd={groupEnd}
                avatar={
                  mine ? undefined : groupEnd ? (
                    <Avatar src={activeUser?.avatar ?? ''} name={activeUser?.login ?? ''} size={32} />
                  ) : null
                }
                read={m.id <= peerRead}
                selecting={selection !== null}
                selected={!!selection?.includes(m.id)}
                onToggle={() => toggleSelect(m.id)}
                pinned={isPinned(m.id)}
                onReact={(emoji) => void react(m.id, emoji)}
                myId={myId}
                peerLogin={activeUser?.login ?? ''}
                onJump={(id) => void scrollToMessage(id)}
                onMenu={(x, y) => setMenu({ x, y, message: m })}
              />
            </Fragment>
          )
        })}
      </div>
      {(farFromBottom || detached) && (
        <button
          type='button'
          className={cl.downButton}
          onClick={goDown}
          title={detached ? 'К последним сообщениям' : 'Вниз'}
          aria-label={detached ? 'К последним сообщениям' : 'Вниз'}
        >
          <ChevronDownIcon />
          {(detached ? missedWhileDetached : unseen) > 0 && (
            <span className={cl.downBadge}>{detached ? missedWhileDetached : unseen}</span>
          )}
        </button>
      )}
      <div className={cl.chatBottom} ref={bottom}>
        {error && <p className={`${cl.error} ${cl.glassNote}`}>{error}</p>}
        {notice && <p className={`${cl.notice} ${cl.glassNote}`}>{notice}</p>}
        {selection ? (
          <div className={cl.selectBar}>
            <span className={cl.selectCount}>Выбрано: {selection.length}</span>
            <span className={cl.spacer} />
            <ButtonUI onClick={() => setForwardIds(selection)}>Переслать</ButtonUI>
            <ButtonUI onClick={() => void copySelected()}>Копировать</ButtonUI>
            <ButtonUI onClick={() => void deleteMessages(selection, false)}>Удалить у меня</ButtonUI>
            {allMineSelected && (
              <ButtonUI
                onClick={() => {
                  if (
                    window.confirm(`Удалить выбранные сообщения (${selection.length}) у всех? Это нельзя отменить.`)
                  ) {
                    void deleteMessages(selection, true)
                  }
                }}
              >
                Удалить у всех
              </ButtonUI>
            )}
            <ButtonUI onClick={clearSelection}>Отмена</ButtonUI>
          </div>
        ) : (
          <Composer key={userId} userId={userId} />
        )}
      </div>
    </div>
  )
}
