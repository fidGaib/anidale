import { useMutation } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { CHANGE_PASSWORD, RESEND_VERIFICATION } from '@/shared/graphql/documents/auth'
import { isPasswordReady } from '@/shared/lib/password'
import { FormError } from '@/shared/ui/notice'
import { PasswordMeter } from '@/shared/ui/password-meter'

import { ExportDataRow } from './export-data'
import { EditorActions, SectionCard, SettingRow } from './row'
import { DeleteAccountCard, SessionsCard } from './sessions'
import { LinkedAccountsRows, useHasPassword } from './linked'
import { TotpRow } from './totp'
import sessions from './sessions.module.css'
import cl from './ui.module.css'

/** Раздел «Безопасность»: пароль, активные сеансы, удаление аккаунта. */
export const SecuritySection = () => {
  const [editing, setEditing] = useState(false)
  const [done, setDone] = useState(false)
  const { hasPassword, refetch } = useHasPassword()
  return (
    <div className={sessions.cards}>
      <SectionCard title='Безопасность' note='Пароль и вход в аккаунт.'>
        <SettingRow
          label='Пароль'
          value={hasPassword ? '••••••••' : 'Не задан'}
          hint={
            done ? (
              <span className={cl.success}>Пароль сохранён. Остальные сессии завершены.</span>
            ) : hasPassword ? (
              'При смене пароля все остальные сессии завершатся, текущая останется.'
            ) : (
              'Вы входите через соцсеть. Задайте пароль, чтобы входить и по почте.'
            )
          }
          editLabel={hasPassword ? 'Изменить' : 'Задать'}
          open={editing}
          onEdit={() => {
            setDone(false)
            setEditing(true)
          }}
        >
          <PasswordForm
            hasPassword={hasPassword}
            onCancel={() => setEditing(false)}
            onDone={() => {
              setEditing(false)
              setDone(true)
              void refetch()
            }}
          />
        </SettingRow>
        <TotpRow />
        <LinkedAccountsRows />
        <div className={cl.row}>
          <div className={cl.rowLabel}>Текущая сессия</div>
          <div className={cl.rowValue}>
            <div>Это устройство</div>
          </div>
          <Link to='/signout' className={cl.dangerLink}>
            Выйти
          </Link>
        </div>
      </SectionCard>
      <SessionsCard />
      <DeleteAccountCard />
    </div>
  )
}

const PasswordForm = ({
  hasPassword,
  onCancel,
  onDone,
}: {
  /** false — первый пароль у аккаунта из соцсети: текущего нет */
  hasPassword: boolean
  onCancel: () => void
  onDone: () => void
}) => {
  const me = useRefreshStore((state) => state.refreshData)
  const [oldPass, setOldPass] = useState('')
  const [pass, setPass] = useState('')
  const [pass2, setPass2] = useState('')
  const [changePassword, { loading, error }] = useMutation(CHANGE_PASSWORD)
  const canSubmit = (!hasPassword || Boolean(oldPass)) && isPasswordReady(pass, [me.login, me.email]) && pass2 === pass

  const save = async () => {
    try {
      await changePassword({ variables: { oldPass, pass, pass2 }, fetchPolicy: 'network-only' })
      onDone()
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  return (
    <div className={cl.stack}>
      {hasPassword && (
        <label className={cl.labeled}>
          Текущий пароль
          <input
            className={cl.control}
            type='password'
            autoFocus
            value={oldPass}
            onChange={(e) => setOldPass(e.target.value)}
            autoComplete='current-password'
          />
        </label>
      )}
      <label className={cl.labeled}>
        Новый пароль
        <input
          className={cl.control}
          type='password'
          autoFocus={!hasPassword}
          value={pass}
          onChange={(e) => setPass(e.target.value)}
          autoComplete='new-password'
        />
      </label>
      <PasswordMeter password={pass} userInputs={[me.login, me.email]} />
      <label className={cl.labeled}>
        Повторите новый пароль
        <input
          className={cl.control}
          type='password'
          value={pass2}
          onChange={(e) => setPass2(e.target.value)}
          autoComplete='new-password'
        />
      </label>
      <FormError>{pass2 && pass2 !== pass ? 'Пароли не совпадают' : error?.message}</FormError>
      <EditorActions
        onSave={save}
        onCancel={onCancel}
        saveLabel={hasPassword ? 'Сменить пароль' : 'Задать пароль'}
        disabled={!canSubmit}
        loading={loading}
      />
    </div>
  )
}

/** Раздел «Аккаунт»: почта и её подтверждение. */
export const AccountSection = () => {
  const me = useRefreshStore((state) => state.refreshData)
  const [resend, { data, loading, error }] = useMutation(RESEND_VERIFICATION)
  const sent = Boolean(data?.resendVerificationEmail)

  return (
    <SectionCard title='Аккаунт' note='Почта нужна для входа и восстановления пароля.'>
      <SettingRow
        label='Электронная почта'
        value={
          <span className={cl.inline}>
            {me.email}
            {me.isActivated ? (
              <span className={cl.badge}>Подтверждена</span>
            ) : (
              <span className={`${cl.badge} ${cl.badgeWarn}`}>Не подтверждена</span>
            )}
          </span>
        }
        hint={
          me.isActivated
            ? 'Сменить почту на сайте пока нельзя.'
            : sent
            ? 'Письмо отправлено — проверьте почту и перейдите по ссылке.'
            : error?.message || 'Без подтверждения часть возможностей недоступна. Ссылка в письме действует 24 часа.'
        }
        editLabel={loading ? 'Отправка…' : 'Отправить письмо'}
        onEdit={!me.isActivated && !sent ? () => resend().catch(() => undefined) : undefined}
      />
      <SettingRow label='Логин' value={me.login} hint='Меняется в разделе «Профиль».' />
      <ExportDataRow />
    </SectionCard>
  )
}
