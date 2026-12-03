import { useQuery } from '@apollo/client'
import { ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { PROFILE } from '@/shared/graphql/documents/users'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'

import { NotificationsSection } from './notifications'
import { BlacklistSection } from './blacklist'
import { PhotosSection } from './photos'
import { PrivacySection } from './privacy'
import { ProfileSection } from './profile'
import { AccountSection, SecuritySection } from './security'
import type { ProfileData, SectionId } from './types'
import cl from './ui.module.css'

/** Простые контурные значки разделов (свои, под цвет текста). */
const icon = (path: ReactNode) => (
  <svg viewBox='0 0 24 24' width='20' height='20' fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round' aria-hidden>
    {path}
  </svg>
)

const SECTIONS: { id: SectionId; title: string; caption: string; icon: ReactNode }[] = [
  {
    id: 'profile',
    title: 'Профиль',
    caption: 'Логин, статус, город, о себе',
    icon: icon(
      <>
        <circle cx='12' cy='8' r='4' />
        <path d='M4 20c1.5-4 4.5-6 8-6s6.5 2 8 6' />
      </>,
    ),
  },
  {
    id: 'photos',
    title: 'Фото и обложка',
    caption: 'Фотография профиля и обложка',
    icon: icon(
      <>
        <rect x='3' y='5' width='18' height='14' rx='3' />
        <circle cx='9' cy='10' r='2' />
        <path d='M21 16l-5-5-8 8' />
      </>,
    ),
  },
  {
    id: 'account',
    title: 'Аккаунт',
    caption: 'Почта и подтверждение',
    icon: icon(
      <>
        <rect x='3' y='5' width='18' height='14' rx='3' />
        <path d='M4 7l8 6 8-6' />
      </>,
    ),
  },
  {
    id: 'notifications',
    title: 'Уведомления',
    caption: 'О чём сообщать',
    icon: icon(
      <>
        <path d='M6 16V11a6 6 0 0 1 12 0v5l2 2H4z' />
        <path d='M10 20a2 2 0 0 0 4 0' />
      </>,
    ),
  },
  {
    id: 'security',
    title: 'Безопасность',
    caption: 'Пароль и сессии',
    icon: icon(
      <>
        <path d='M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z' />
        <path d='M9 12l2 2 4-4' />
      </>,
    ),
  },
  {
    id: 'privacy',
    title: 'Приватность',
    caption: 'Кто видит страницу и пишет вам',
    icon: icon(
      <>
        <rect x='5' y='11' width='14' height='10' rx='2' />
        <path d='M8 11V8a4 4 0 0 1 8 0v3' />
      </>,
    ),
  },
  {
    id: 'blacklist',
    title: 'Чёрный список',
    caption: 'Заблокированные люди',
    icon: icon(
      <>
        <circle cx='12' cy='12' r='9' />
        <path d='M5.6 5.6l12.8 12.8' />
      </>,
    ),
  },
]

const isSection = (value: string | null): value is SectionId => SECTIONS.some((s) => s.id === value)

/**
 * Настройки: слева меню разделов, справа карточка выбранного.
 * Раздел — в адресе (?section=…): на телефоне без него показывается только меню, с ним — только раздел.
 */
export const SettingsLayout = () => {
  const me = useRefreshStore((state) => state.refreshData)
  const [params, setParams] = useSearchParams()
  const raw = params.get('section')
  const chosen = isSection(raw) ? raw : null
  const active: SectionId = chosen ?? 'profile'
  const avatar = useSrcAvatar(me.avatar ?? '')

  const { data } = useQuery(PROFILE, {
    variables: { id: me.id ?? 0 },
    skip: !me.id,
    fetchPolicy: 'network-only',
  })
  const user = data?.getUser as ProfileData | undefined
  const current = SECTIONS.find((s) => s.id === active) ?? SECTIONS[0]

  return (
    <div className={cl.layout} data-mobile-view={chosen ? 'section' : 'menu'}>
      <nav className={cl.menu} aria-label='Разделы настроек'>
        <div className={cl.me}>
          {avatar ? <img src={avatar} alt='' /> : <span className={cl.mePlaceholder} />}
          <div>
            <strong>{me.login}</strong>
            <small>{me.email}</small>
          </div>
        </div>
        <ul>
          {SECTIONS.map((section) => (
            <li key={section.id}>
              <button
                type='button'
                className={`${cl.menuItem} ${section.id === active ? cl.menuItemActive : ''}`}
                aria-current={section.id === active ? 'page' : undefined}
                onClick={() => setParams({ section: section.id })}
              >
                <span className={cl.menuIcon}>{section.icon}</span>
                <span className={cl.menuText}>
                  {section.title}
                  <small>{section.caption}</small>
                </span>
                <span className={cl.chevron} aria-hidden>
                  ›
                </span>
              </button>
            </li>
          ))}
        </ul>
      </nav>

      <main className={cl.panel}>
        <button type='button' className={cl.back} onClick={() => setParams({})}>
          <span aria-hidden>‹</span> Назад
          <span className={cl.backTitle}>{current.title}</span>
        </button>
        {active === 'profile' && <ProfileSection user={user} />}
        {active === 'photos' && <PhotosSection user={user} />}
        {active === 'account' && <AccountSection />}
        {active === 'security' && <SecuritySection />}
        {active === 'notifications' && <NotificationsSection />}
        {active === 'privacy' && <PrivacySection />}
        {active === 'blacklist' && <BlacklistSection />}
      </main>
    </div>
  )
}
