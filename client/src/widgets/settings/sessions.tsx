import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { DELETE_ACCOUNT, END_OTHER_SESSIONS, END_SESSION, SESSIONS } from '@/shared/graphql/documents/account'
import { toTimestamp } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import { useHasPassword } from './linked'
import { SectionCard, SettingRow } from './row'
import { formatActivity, formatDeletionDay, formatMoment, sessionTitle } from './sessions-format'
import cl from './sessions.module.css'
import base from './ui.module.css'

type Session = {
  id: number
  browser: string
  os: string
  mobile: boolean
  ip: string
  createdAt: unknown
  lastActiveAt: unknown
  current: boolean
}

const DeviceIcon = ({ mobile }: { mobile: boolean }) => (
  <svg
    viewBox='0 0 24 24'
    width='22'
    height='22'
    fill='none'
    stroke='currentColor'
    strokeWidth='1.8'
    strokeLinecap='round'
    aria-hidden
  >
    {mobile ? (
      <>
        <rect x='7' y='3' width='10' height='18' rx='2' />
        <path d='M11 18h2' />
      </>
    ) : (
      <>
        <rect x='3' y='4' width='18' height='12' rx='2' />
        <path d='M8 20h8M12 16v4' />
      </>
    )}
  </svg>
)

/** «Активные сеансы»: где выполнен вход, с кнопками «Завершить». */
export const SessionsCard = () => {
  const { data, loading, error, refetch } = useQuery(SESSIONS, { fetchPolicy: 'network-only' })
  const [endSession] = useMutation(END_SESSION)
  const [endOthers, { loading: endingAll }] = useMutation(END_OTHER_SESSIONS)
  const [ending, setEnding] = useState<number | null>(null)
  const [actionError, setActionError] = useState('')
  const [notice, setNotice] = useState('')
  const sessions = (data?.sessions ?? []) as Session[]
  const others = sessions.filter((s) => !s.current).length

  const end = async (id: number) => {
    setEnding(id)
    setActionError('')
    setNotice('')
    try {
      await endSession({ variables: { id } })
      await refetch()
      setNotice('Сеанс завершён.')
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'Не удалось завершить сеанс')
    } finally {
      setEnding(null)
    }
  }

  const endAll = async () => {
    setActionError('')
    setNotice('')
    try {
      const result = await endOthers()
      await refetch()
      const n = result.data?.endOtherSessions ?? 0
      setNotice(n > 0 ? `Завершено сеансов: ${n}.` : 'Других сеансов не было.')
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'Не удалось завершить сеансы')
    }
  }

  return (
    <SectionCard
      title='Активные сеансы'
      note='Устройства, на которых выполнен вход. Если какое-то вам незнакомо — завершите его и смените пароль.'
    >
      {loading && !data && <div className={cl.empty}>Загрузка…</div>}
      {error && <div className={cl.empty}>Не удалось загрузить сеансы: {error.message}</div>}
      <ul className={cl.list} aria-label='Активные сеансы'>
        {sessions.map((s) => (
          <li key={s.id} className={cl.session} data-testid='session'>
            <span className={cl.icon}>
              <DeviceIcon mobile={s.mobile} />
            </span>
            <div className={cl.info}>
              <div className={cl.title}>
                {sessionTitle(s)}
                {s.current && <span className={base.badge}>Текущий сеанс</span>}
              </div>
              <div className={cl.meta}>
                IP {s.ip} · вход {formatMoment(toTimestamp(s.createdAt))}
                {!s.current && <> · активность: {formatActivity(toTimestamp(s.lastActiveAt))}</>}
              </div>
            </div>
            {!s.current && (
              <Btn
                variant='ghost'
                className={cl.end}
                disabled={ending === s.id}
                onClick={() => end(s.id)}
                aria-label={`Завершить сеанс: ${sessionTitle(s)}`}
              >
                {ending === s.id ? 'Завершение…' : 'Завершить'}
              </Btn>
            )}
          </li>
        ))}
      </ul>
      <div className={cl.footer}>
        <Btn variant='danger' onClick={endAll} disabled={endingAll || others === 0}>
          {endingAll ? 'Завершение…' : 'Завершить все сеансы, кроме текущего'}
        </Btn>
        {notice && <span className={base.success}>{notice}</span>}
        <FormError>{actionError}</FormError>
      </div>
    </SectionCard>
  )
}

/** «Удаление аккаунта»: предупреждение, пароль (без пароля — слово «удалить») и 7 дней на передумать. */
export const DeleteAccountCard = () => {
  const { hasPassword } = useHasPassword()
  const [open, setOpen] = useState(false)
  const [pass, setPass] = useState('')
  const [deleteAccount, { loading, error }] = useMutation(DELETE_ACCOUNT)
  const [until, setUntil] = useState(0)
  const reset = useRefreshStore((state) => state.reset)
  const navigate = useNavigate()

  const submit = async () => {
    try {
      const result = await deleteAccount({ variables: { pass } })
      setUntil(toTimestamp(result.data?.deleteAccount))
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  // Сервер уже завершил все сеансы; сессию в браузере сбрасываем, когда человек прочитает сообщение
  const leave = () => {
    reset()
    navigate('/signin', { replace: true })
  }

  if (until) {
    return (
      <SectionCard title='Удаление аккаунта'>
        <div className={cl.deleted} role='status'>
          <strong>Аккаунт будет удалён {formatDeletionDay(until)}.</strong>
          <p>
            Вы вышли на всех устройствах, страница уже скрыта. Передумали? Просто войдите в аккаунт до этой даты —
            удаление отменится.
          </p>
          <Btn variant='primary' onClick={leave}>
            Понятно
          </Btn>
        </div>
      </SectionCard>
    )
  }

  return (
    <SectionCard title='Удаление аккаунта'>
      <SettingRow
        label='Удалить аккаунт'
        value='Страница, записи и фотографии будут удалены'
        hint='7 дней удаление можно отменить, войдя в аккаунт.'
        editLabel='Удалить'
        open={open}
        onEdit={() => setOpen(true)}
      >
        <div className={base.stack}>
          <div className={cl.warning}>
            <strong>Что произойдёт</strong>
            <ul>
              <li>Вы выйдете на всех устройствах, а страница сразу станет недоступна другим.</li>
              <li>
                Через 7 дней удалятся профиль, записи на стене, фото, видео, музыка и истории, подписки, закладки и
                списки аниме. Почта освободится.
              </li>
              <li>
                Ваши сообщения в чужих диалогах и комментарии останутся — подписанные «Удалённый пользователь».
                Сообщества, которые вы создали, тоже останутся.
              </li>
              <li>До окончательного удаления его можно отменить: просто войдите в аккаунт.</li>
            </ul>
          </div>
          <label className={base.labeled}>
            {hasPassword ? 'Пароль от аккаунта' : 'Для подтверждения введите слово «удалить»'}
            <input
              className={base.control}
              type={hasPassword ? 'password' : 'text'}
              autoFocus
              value={pass}
              onChange={(e) => setPass(e.target.value)}
              autoComplete={hasPassword ? 'current-password' : 'off'}
            />
          </label>
          <FormError>{error?.message}</FormError>
          <div className={base.editorActions}>
            <Btn variant='danger' onClick={submit} disabled={(hasPassword ? !pass : pass.trim().toLowerCase() !== 'удалить') || loading}>
              {loading ? 'Удаление…' : 'Удалить аккаунт'}
            </Btn>
            <Btn
              variant='secondary'
              disabled={loading}
              onClick={() => {
                setOpen(false)
                setPass('')
              }}
            >
              Отмена
            </Btn>
          </div>
        </div>
      </SettingRow>
    </SectionCard>
  )
}
