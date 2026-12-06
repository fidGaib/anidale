import { useMutation } from '@apollo/client'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { parseTelegramHash, recallTelegram } from '@/features/auth/social'
import { TELEGRAM_AUTH } from '@/shared/graphql/documents/social'
import Content from '@/shared/content'

import cl from '../auth-pages.module.css'

/** Возврат с oauth.telegram.org: данные в #tgAuthResult → вход, регистрация или привязка. */
export const TelegramCallback = () => {
  document.title = 'AniDale - Вход через Telegram'
  const [auth] = useMutation(TELEGRAM_AUTH)
  const [error, setError] = useState('')
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    const data = parseTelegramHash(window.location.hash)
    const { mode, consent } = recallTelegram()
    if (!data) {
      setError('Telegram не передал данные входа. Попробуйте ещё раз.')
      return
    }
    const link = mode === 'link'
    auth({ variables: { data, link, consent } })
      .then(({ data: res }) => {
        const user = res?.telegramAuth
        if (link) window.location.replace('/settings?section=security&linked=telegram')
        else if (user?.totpTicket) window.location.replace('/signin?totp=' + encodeURIComponent(user.totpTicket))
        else if (user) window.location.replace(`/profile/${user.id}`)
      })
      .catch((e: Error) => {
        if (!link && /согласие/i.test(e.message)) window.location.replace('/signup?social=telegram')
        else setError(e.message)
      })
  }, [auth])

  return (
    <Content>
      <div className={cl.page}>
        <section className={cl.card}>
          <h1 className={cl.title}>Вход через Telegram</h1>
          {error ? (
            <>
              <p className={`${cl.message} ${cl.error}`}>{error}</p>
              <p className={cl.text}>
                <Link className={cl.link} to='/signin'>
                  Вернуться ко входу
                </Link>
              </p>
            </>
          ) : (
            <p className={cl.text}>Проверяем данные Telegram…</p>
          )}
        </section>
      </div>
    </Content>
  )
}
