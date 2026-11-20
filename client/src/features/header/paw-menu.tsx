import { CSSProperties, useEffect, useId, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { useMessagesStore } from '@/features/messages'
import { assetUrl } from '@/shared/config'
import { useDarkModeStore } from '@/shared/lib/theme'

import cl from './paw-menu.module.css'

interface PawItem {
  text: string
  icon: string
  link?: string
  onClick?: () => void
  badge?: number
}

/**
 * Главное меню: кнопка внизу по центру. При наведении (или нажатии на телефоне) пункты — следы лап —
 * по очереди выходят радугой над кнопкой: слева направо, то левой, то правой лапой.
 * Подписей нет: название пункта — во всплывающей подсказке и для экранного диктора.
 */
export const PawMenu = () => {
  const refreshData = useRefreshStore((state) => state.refreshData)
  const setTheme = useDarkModeStore((store) => store.setTheme)
  const unread = useMessagesStore((s) => s.conversations.reduce((sum, c) => sum + (c.muted ? 0 : c.unread), 0))
  const [open, setOpen] = useState(false)
  const dockRef = useRef<HTMLDivElement>(null)
  const listId = useId()
  const { pathname } = useLocation()

  // Переход на другую страницу закрывает меню
  useEffect(() => setOpen(false), [pathname])

  // Открытое нажатием меню закрывается кликом мимо и клавишей Esc
  useEffect(() => {
    if (!open) return
    const onPointer = (event: PointerEvent) => {
      if (!dockRef.current?.contains(event.target as Node)) setOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const signedIn = (refreshData.id ?? 0) > 0
  const items: PawItem[] = signedIn
    ? [
        { link: `/profile/${refreshData.id}`, text: 'Профиль', icon: 'profile.svg' },
        { link: '/feed', text: 'Лента', icon: 'feed.svg' },
        { link: '/messages', text: 'Мессенджер', icon: 'chat.svg', badge: unread },
        { link: '/friends', text: 'Друзья', icon: 'friends.svg' },
        { link: '/communities', text: 'Сообщества', icon: 'groups.svg' },
        { link: '/bookmarks', text: 'Закладки', icon: 'note.svg' },
        { link: '/music', text: 'Музыка', icon: 'music.svg' },
        { link: '/anime', text: 'Аниме', icon: 'manga.svg' },
        ...(refreshData.isAdmin ? [{ link: '/admin/anime', text: 'Админка', icon: 'edit.svg' }] : []),
        { link: '/settings', text: 'Настройки', icon: 'settings.svg' },
        { onClick: setTheme, text: 'Тёмный режим', icon: 'turn.svg' },
        { link: '/signout', text: 'Выйти', icon: 'logout.svg' },
      ]
    : [
        { link: '/feed', text: 'Лента', icon: 'feed.svg' },
        { onClick: setTheme, text: 'Тёмный режим', icon: 'turn.svg' },
        { link: '/signin', text: 'Войти', icon: 'sigin.svg' },
      ]

  return (
    <div className={cl.dock} ref={dockRef} data-open={open || undefined}>
      <nav aria-label='Главное меню'>
        <ul id={listId} className={cl.arc} style={{ '--count': items.length } as CSSProperties}>
          {items.map((item, i) => {
            // Место на дуге: 180° — левый край радуги, 0° — правый
            const angle = items.length > 1 ? 180 - (i * 180) / (items.length - 1) : 90
            const print = (
              <span className={`playground ${cl.print}`}>
                <img src={assetUrl('icons/' + item.icon)} alt='' />
                {item.badge ? <span className={cl.badge}>{item.badge > 99 ? '99+' : item.badge}</span> : null}
              </span>
            )
            return (
              <li
                key={item.text}
                className={`${cl.step} ${i % 2 === 0 ? cl.left : cl.right}`}
                style={{ '--i': i, '--a': `${angle}deg` } as CSSProperties}
              >
                {item.link ? (
                  <Link
                    to={item.link}
                    className={cl.action}
                    title={item.text}
                    aria-label={item.text}
                    onClick={() => setOpen(false)}
                  >
                    {print}
                  </Link>
                ) : (
                  <button
                    type='button'
                    className={cl.action}
                    title={item.text}
                    aria-label={item.text}
                    onClick={item.onClick}
                  >
                    {print}
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      </nav>
      <button
        type='button'
        className={`playground ${cl.menuButton}`}
        aria-label='Главное меню'
        aria-expanded={open}
        aria-controls={listId}
        onClick={() => setOpen((value) => !value)}
      >
        <img className={cl.menuIcon} src={assetUrl('icons/menu.svg')} alt='' />
        {signedIn && unread > 0 && <span className={cl.badge}>{unread > 99 ? '99+' : unread}</span>}
      </button>
    </div>
  )
}
