import { ReactNode, useState } from 'react'
import { Link } from 'react-router-dom'

import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'

import type { FriendUser } from './api'
import cl from './ui.module.css'

export type { FriendUser, Relation } from './api'

/** Аватар с запасным вариантом: если картинка не загрузилась, показываем первую букву логина. */
export const FriendAvatar = ({ user, online }: { user: FriendUser; online?: boolean }) => {
  const src = useSrcAvatar(user.avatar)
  const [failed, setFailed] = useState(false)
  return (
    <span className={cl.avatar}>
      {src && !failed ? (
        <img src={src} alt='' loading='lazy' onError={() => setFailed(true)} />
      ) : (
        <span className={cl.letter} aria-hidden>
          {user.login.slice(0, 1).toUpperCase()}
        </span>
      )}
      {online && <span className={cl.online} title='В сети' data-testid='online-dot' />}
    </span>
  )
}

interface CardProps {
  user: FriendUser
  online?: boolean
  /** Строка под именем: статус, «в сети», город. */
  subtitle?: ReactNode
  /** Ссылки под именем (например, «Написать сообщение»). */
  links?: ReactNode
  /** Кнопки действий; на узком экране переносятся под имя. */
  actions?: ReactNode
  /** Меню «…» — всегда справа. */
  menu?: ReactNode
}

/** Карточка человека в списке друзей: крупный аватар, имя, строка о нём, действия. */
export const FriendCard = ({ user, online, subtitle, links, actions, menu }: CardProps) => (
  <li className={cl.card} data-testid='friend-card'>
    <Link to={`/profile/${user.id}`} className={cl.avatarLink} aria-label={`Профиль ${user.login}`}>
      <FriendAvatar user={user} online={online} />
    </Link>
    <div className={cl.info}>
      <Link to={`/profile/${user.id}`} className={cl.name}>
        {user.login}
      </Link>
      {subtitle && <div className={cl.subtitle}>{subtitle}</div>}
      {links && <div className={cl.links}>{links}</div>}
    </div>
    {actions && <div className={cl.actions}>{actions}</div>}
    {menu && <div className={cl.menu}>{menu}</div>}
  </li>
)
