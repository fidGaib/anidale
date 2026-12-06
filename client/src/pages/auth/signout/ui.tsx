import { useQuery } from '@apollo/client'
import { useEffect } from 'react'
import { useNavigate } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { SIGNOUT } from '@/shared/graphql/documents/auth'
import { unsubscribeWebPush } from '@/shared/lib/web-push'

export const Signout = () => {
  const { data, loading, error } = useQuery(SIGNOUT, {
    fetchPolicy: 'network-only',
    notifyOnNetworkStatusChange: false,
  })
  const [reset] = useRefreshStore((state) => [state.reset])
  const navigate = useNavigate()
  useEffect(() => {
    if (loading) return
    if (error) {
      console.error('Ошибка выхода:', error)
      // Можно показать уведомление пользователю
      navigate('/error', { state: { message: 'Не удалось выйти из системы' } })
      return
    }
    // Уведомления прежнего аккаунта больше не должны приходить в этот браузер
    void unsubscribeWebPush().catch(() => undefined)
    if (data?.logout === true) {
      reset()
      navigate('/signin', { replace: true })
    } else {
      console.warn('Выход не подтверждён сервером')
      navigate('/signin', { replace: true })
    }
  }, [data, loading, error, reset, navigate])
  if (loading) {
    return <div>Выход...</div>
  }

  return null
}
