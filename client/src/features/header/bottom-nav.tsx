import { useEffect, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { useMessagesStore } from '@/features/messages/module'
import { assetUrl } from '@/shared/config'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { useDarkModeStore } from '@/shared/lib/theme'

import cl from './bottom-nav.module.css'

interface NavItem {
  text: string
  icon: string
  link?: string
  onClick?: () => void
  badge?: number
}

const isActive = (pathname: string, link?: string) =>
  Boolean(link) && (pathname === link || pathname.startsWith(`${link}/`))

const Badge = ({ count }: { count?: number }) =>
  count ? <span className={cl.badge}>{count > 99 ? '99+' : count}</span> : null

/**
 * Главное меню как в мобильных приложениях: панель вкладок внизу экрана. Основные разделы — вкладками,
 * остальное — в «Сервисах»: шторка снизу с плиткой разделов.
 */
export const BottomNav = () => {
  const refreshData = useRefreshStore((state) => state.refreshData)
  const setTheme = useDarkModeStore((store) => store.setTheme)
  const unread = useMessagesStore((s) => s.conversations.reduce((sum, c) => sum + (c.muted ? 0 : c.unread), 0))
  const [sheet, setSheet] = useState(false)
  const { pathname } = useLocation()
  const avatar = useSrcAvatar(refreshData.avatar || '')
  const profileLink = `/profile/${refreshData.id}`
  const signedIn = (refreshData.id ?? 0) > 0

  // Переход на другую страницу закрывает шторку
  useEffect(() => setSheet(false), [pathname])

  useEffect(() => {
    if (!sheet) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setSheet(false)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [sheet])

  const tabs: NavItem[] = signedIn
    ? [
        { link: '/feed', text: 'Лента', icon: 'feed.svg' },
        { link: '/anime', text: 'Аниме', icon: 'manga.svg' },
        { link: '/messages', text: 'Сообщения', icon: 'chat.svg', badge: unread },
        { link: '/music', text: 'Музыка', icon: 'music.svg' },
      ]
    : [
        { link: '/feed', text: 'Лента', icon: 'feed.svg' },
        { link: '/anime', text: 'Аниме', icon: 'manga.svg' },
        { link: '/signin', text: 'Войти', icon: 'sigin.svg' },
      ]

  const services: NavItem[] = signedIn
    ? [
        { link: '/friends', text: 'Друзья', icon: 'friends.svg' },
        { link: '/communities', text: 'Сообщества', icon: 'groups.svg' },
        { link: '/bookmarks', text: 'Закладки', icon: 'bookmark.svg' },
        { link: '/article/new', text: 'Статья', icon: 'arts.svg' },
        ...(refreshData.isAdmin ? [{ link: '/admin/anime', text: 'Админка', icon: 'select.svg' }] : []),
        { link: '/settings', text: 'Настройки', icon: 'settings.svg' },
        { onClick: setTheme, text: 'Тёмный режим', icon: 'turn.svg' },
        { link: '/signout', text: 'Выйти', icon: 'logout.svg' },
      ]
    : [{ onClick: setTheme, text: 'Тёмный режим', icon: 'turn.svg' }]

  // «Сервисы» подсвечены, когда открыта шторка или один из её разделов
  const servicesActive = sheet || services.some((item) => isActive(pathname, item.link))

  return (
    <>
      {sheet && <div className={cl.backdrop} onClick={() => setSheet(false)} aria-hidden='true' />}
      <div
        id='services-sheet'
        className={`playground ${cl.sheet}`}
        data-open={sheet || undefined}
        role='dialog'
        aria-label='Сервисы'
        aria-hidden={!sheet}
      >
        <span className={cl.handle} aria-hidden='true' />
        <div className={cl.grid}>
          {services.map((item) =>
            item.link ? (
              <Link
                key={item.text}
                to={item.link}
                className={`${cl.tile} ${isActive(pathname, item.link) ? cl.active : ''}`}
                tabIndex={sheet ? 0 : -1}
              >
                <span className={cl.tileIcon}>
                  <img src={assetUrl('icons/' + item.icon)} alt='' />
                </span>
                <span>{item.text}</span>
              </Link>
            ) : (
              <button
                key={item.text}
                type='button'
                className={cl.tile}
                tabIndex={sheet ? 0 : -1}
                onClick={item.onClick}
              >
                <span className={cl.tileIcon}>
                  <img src={assetUrl('icons/' + item.icon)} alt='' />
                </span>
                <span>{item.text}</span>
              </button>
            ),
          )}
        </div>
      </div>

      <nav className={`playground ${cl.bar}`} aria-label='Главное меню'>
        {tabs.map((item) => (
          <Link
            key={item.text}
            to={item.link ?? '/'}
            className={`${cl.tab} ${isActive(pathname, item.link) ? cl.active : ''}`}
            aria-current={isActive(pathname, item.link) ? 'page' : undefined}
            title={item.text}
          >
            <span className={cl.tabIcon}>
              <img src={assetUrl('icons/' + item.icon)} alt='' />
              <Badge count={item.badge} />
            </span>
            <span className={cl.tabText}>{item.text}</span>
          </Link>
        ))}
        <button
          type='button'
          className={`${cl.tab} ${servicesActive ? cl.active : ''}`}
          aria-expanded={sheet}
          aria-controls='services-sheet'
          onClick={() => setSheet((value) => !value)}
          title='Сервисы'
        >
          <span className={cl.tabIcon}>
            <img src={assetUrl('icons/menu.svg')} alt='' />
          </span>
          <span className={cl.tabText}>Сервисы</span>
        </button>
        {signedIn && (
          <Link
            to={profileLink}
            className={`${cl.tab} ${isActive(pathname, profileLink) ? cl.active : ''}`}
            aria-current={isActive(pathname, profileLink) ? 'page' : undefined}
            title='Профиль'
          >
            <span className={cl.avatar}>
              <img src={avatar} alt='' />
            </span>
            <span className={cl.tabText}>Профиль</span>
          </Link>
        )}
      </nav>
    </>
  )
}
