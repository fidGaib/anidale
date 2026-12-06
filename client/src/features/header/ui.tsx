import { useRefreshStore } from '@/entities/session'
import { NotificationBell } from '@/features/notifications/ui'

export const NotificationHeader = () => {
  const [refreshData] = useRefreshStore((state) => [state.refreshData])
  // Гостю уведомления не нужны; пустой блок сохраняет прижатие поиска и меню к правому краю
  return refreshData.id === 0 ? <div style={{ marginLeft: 'auto' }}></div> : <NotificationBell />
}
