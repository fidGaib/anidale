import { MouseEvent, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import { CommunityAvatar, CommunityListItem, membersLabel } from '@/entities/community'
import { Btn } from '@/shared/ui/btn'
import { ContextMenu, ContextMenuItem } from '@/shared/ui/context-menu'

import cl from './card.module.css'

export interface CommunityCardData extends CommunityListItem {
  isMember: boolean
  isAdmin: boolean
  isOwner: boolean
  isClosed: boolean
}

interface Props {
  community: CommunityCardData
  /** Заявка в закрытое сообщество уже подана. */
  requested: boolean
  /** Идёт вступление или выход. */
  busy: boolean
  onJoin: () => void
  onLeave: () => void
}

const Lock = () => (
  <svg className={cl.lock} viewBox='0 0 16 16' aria-hidden='true'>
    <path
      d='M5 7V5a3 3 0 0 1 6 0v2h.5A1.5 1.5 0 0 1 13 8.5v5a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 3 13.5v-5A1.5 1.5 0 0 1 4.5 7H5Zm1.5 0h3V5a1.5 1.5 0 0 0-3 0v2Z'
      fill='currentColor'
    />
  </svg>
)

/** Карточка в списке сообществ: аватарка, название, тематика, участники, подписка и меню «…». */
export const CommunityCard = ({ community, requested, busy, onJoin, onLeave }: Props) => {
  const navigate = useNavigate()
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const link = `/community/${community.id}`
  const topic = community.status || community.description

  // Иначе меню закроется по mousedown и тут же откроется снова по click
  const keepMenu = (e: MouseEvent) => menu && e.stopPropagation()
  const openMenu = (e: MouseEvent<HTMLButtonElement>) => {
    if (menu) return setMenu(null)
    const rect = e.currentTarget.getBoundingClientRect()
    setMenu({ x: rect.right - 200, y: rect.bottom + 4 })
  }

  const items: ContextMenuItem[] = [
    { label: 'Открыть сообщество', onClick: () => navigate(link), svg: '/icons/groups.svg' },
    {
      label: 'Отписаться',
      onClick: onLeave,
      svg: '/icons/logout.svg',
      danger: true,
      // Создатель из своего сообщества выйти не может
      hidden: !community.isMember || community.isOwner,
    },
  ]

  let action
  if (community.isOwner) action = <span className={cl.role}>Вы создатель</span>
  else if (community.isMember)
    action = (
      <Btn className={cl.main} disabled={busy} onMouseDown={keepMenu} onClick={openMenu} aria-haspopup='menu'>
        <span className={cl.check} aria-hidden='true'>
          ✓
        </span>
        Вы подписаны
      </Btn>
    )
  else if (requested)
    action = (
      <Btn className={cl.main} disabled>
        Заявка отправлена
      </Btn>
    )
  else
    action = (
      <Btn className={cl.main} variant='primary' disabled={busy} onClick={onJoin}>
        {community.isClosed ? 'Подать заявку' : 'Подписаться'}
      </Btn>
    )

  return (
    <li className={cl.card} data-testid='community-card'>
      <Link to={link} className={cl.avatar} tabIndex={-1} aria-hidden='true'>
        <CommunityAvatar name={community.name} avatar={community.avatar} size={72} />
      </Link>
      <div className={cl.body}>
        <Link to={link} className={cl.name}>
          {community.name}
        </Link>
        {topic && <span className={cl.topic}>{topic}</span>}
        <span className={cl.meta}>
          {community.isClosed && (
            <span className={cl.closed}>
              <Lock />
              Закрытое
            </span>
          )}
          <span>{membersLabel(community.membersCount)}</span>
          {community.isAdmin && !community.isOwner && <span className={cl.admin}>Вы администратор</span>}
        </span>
      </div>
      <div className={cl.actions}>
        {action}
        <button
          type='button'
          className={cl.more}
          aria-label='Ещё'
          aria-haspopup='menu'
          aria-expanded={!!menu}
          onMouseDown={keepMenu}
          onClick={openMenu}
        >
          <span />
          <span />
          <span />
        </button>
      </div>
      {menu && <ContextMenu x={menu.x} y={menu.y} items={items} onClose={() => setMenu(null)} />}
    </li>
  )
}
