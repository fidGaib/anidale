import { useMutation, useQuery } from '@apollo/client'
import { useEffect, useState } from 'react'

import { REGISTER_PUSH_TOKEN, UNREGISTER_PUSH_TOKEN, WEB_PUSH_KEY } from '@/shared/graphql/documents/notifications'
import {
  currentSubscription,
  subscribeWebPush,
  unsubscribeWebPush,
  webPushSupported,
} from '@/shared/lib/web-push'
import { FormError } from '@/shared/ui/notice'

import { Switch } from './notifications'
import cl from './notifications.module.css'

/** Строка «Уведомления в браузере»: подписка этого браузера на push. Без ключа на сервере не показывается. */
export const WebPushRow = () => {
  const { data } = useQuery(WEB_PUSH_KEY)
  const [register] = useMutation(REGISTER_PUSH_TOKEN)
  const [unregister] = useMutation(UNREGISTER_PUSH_TOKEN)
  const [enabled, setEnabled] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const supported = webPushSupported()
  const key = data?.webPushKey ?? ''

  useEffect(() => {
    if (!supported || !key) return
    let alive = true
    void currentSubscription()
      .then(async (sub) => {
        if (!alive) return
        const on = !!sub && Notification.permission === 'granted'
        setEnabled(on)
        // Подписка могла смениться (браузер её обновляет) — напоминаем серверу о текущей
        if (on && sub) await register({ variables: { token: JSON.stringify(sub), platform: 'web' } })
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [supported, key, register])

  if (!key) return null

  const toggle = async (next: boolean) => {
    setError('')
    setBusy(true)
    try {
      if (next) {
        const token = await subscribeWebPush(key)
        await register({ variables: { token, platform: 'web' } })
      } else {
        const token = await unsubscribeWebPush()
        if (token) await unregister({ variables: { token } })
      }
      setEnabled(next)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось изменить настройку')
    } finally {
      setBusy(false)
    }
  }

  const denied = supported && Notification.permission === 'denied'
  const hint = !supported
    ? 'Этот браузер не поддерживает уведомления. На iPhone добавьте сайт на экран «Домой» и откройте оттуда.'
    : denied
      ? 'Уведомления запрещены в настройках браузера для этого сайта.'
      : 'Сообщения, ответы и новые серии придут, даже когда сайт закрыт. Только в этом браузере.'

  return (
    <div className={cl.group} role='group' aria-label='Браузер'>
      <h3 className={cl.groupTitle}>Браузер</h3>
      <div className={cl.item}>
        <div className={cl.text}>
          <div>Уведомления в браузере</div>
          <small>{hint}</small>
        </div>
        <Switch
          checked={enabled}
          label='Уведомления в браузере'
          disabled={!supported || busy || (denied && !enabled)}
          onChange={(next) => void toggle(next)}
        />
      </div>
      {error && (
        <div className={cl.state}>
          <FormError>{error}</FormError>
        </div>
      )}
    </div>
  )
}
