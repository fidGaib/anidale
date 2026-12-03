import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { NotificationBell } from '@/features/notifications/ui'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'

import cl from './ui.module.css'

/** Аватар в шапке — ссылка на свой профиль. Главное меню — лапка внизу экрана (PawMenu). */
export const UserAvatarLink = () => {
  const refreshData = useRefreshStore((state) => state.refreshData)
  const avatar = useSrcAvatar(refreshData.avatar || '')
  if ((refreshData.id ?? 0) <= 0) return null
  return (
    <Link to={`/profile/${refreshData.id}`} className={cl.userAvatar} aria-label='Мой профиль'>
      <ImageLoading src={avatar} />
    </Link>
  )
}
export const NotificationHeader = () => {
  const [refreshData] = useRefreshStore((state) => [state.refreshData])
  // Гостю уведомления не нужны; пустой блок сохраняет прижатие поиска и меню к правому краю
  return refreshData.id === 0 ? <div style={{ marginLeft: 'auto' }}></div> : <NotificationBell />
}
