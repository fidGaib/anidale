import { useMutation, useQuery } from '@apollo/client'
import { FormEvent, useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import form from '@/features/auth/form.module.css'
import { CHANGE_PASSWORD } from '@/shared/graphql/documents/auth'
import { LOGIN_METHODS } from '@/shared/graphql/documents/social'
import { isPasswordReady, PASSWORD_MIN } from '@/shared/lib/password'
import { Btn } from '@/shared/ui/btn'
import Input from '@/shared/ui/input'
import { PasswordMeter } from '@/shared/ui/password-meter'

import { AuthLayout } from '../layout'

const NAMES: Record<string, string> = { vk: 'ВКонтакте', telegram: 'Telegram' }

/**
 * Обязательный шаг после первого входа через соцсеть: аккаунт без пароля не пользуется сайтом,
 * пока не задаст пароль (см. PasswordGate). Пароль нужен для входа по почте и удаления аккаунта.
 */
export const SetPassword = () => {
  document.title = 'AniDale - Придумайте пароль'
  const me = useRefreshStore((state) => state.refreshData)
  const { data, refetch } = useQuery(LOGIN_METHODS, { fetchPolicy: 'cache-and-network' })
  const [save, { loading, error }] = useMutation(CHANGE_PASSWORD)
  const [pass, setPass] = useState('')
  const [pass2, setPass2] = useState('')
  const provider = data?.loginMethods.linked[0]?.provider
  const ready = isPasswordReady(pass, [me.login, me.email]) && pass === pass2

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    try {
      await save({ variables: { oldPass: '', pass, pass2 }, fetchPolicy: 'network-only' })
      await refetch()
      window.location.href = `/profile/${me.id}`
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }

  return (
    <AuthLayout>
      <form className={form.form} onSubmit={(e) => void submit(e)}>
        <header className={form.head}>
          <h1 className={form.title}>Придумайте пароль</h1>
          <p className={form.subtitle}>
            Вы вошли через {NAMES[provider ?? ''] ?? 'соцсеть'}. Пароль понадобится, чтобы входить по почте
            {me.email ? ` ${me.email}` : ''} и чтобы удалить аккаунт.
          </p>
        </header>
        {error && <p className={form.error}>{error.message}</p>}
        <label className={form.field}>
          <span className={form.label}>Пароль</span>
          <Input
            className={`input ${form.input}`}
            type='password'
            autoComplete='new-password'
            autoFocus
            placeholder={`Не короче ${PASSWORD_MIN} символов`}
            value={pass}
            onChange={(e) => setPass(e.target.value)}
          />
        </label>
        <PasswordMeter password={pass} userInputs={[me.login, me.email]} />
        <label className={form.field}>
          <span className={form.label}>Повторите пароль</span>
          <Input
            className={`input ${form.input}`}
            type='password'
            autoComplete='new-password'
            placeholder='Ещё раз'
            value={pass2}
            onChange={(e) => setPass2(e.target.value)}
          />
        </label>
        {pass2 && pass2 !== pass && <p className={form.fieldError}>Пароли не совпадают</p>}
        <Btn variant='primary' block className={form.submit} type='submit' disabled={!ready || loading}>
          {loading ? 'Сохранение…' : 'Сохранить и продолжить'}
        </Btn>
        <p className={form.footer}>
          <Link to='/signout'>Выйти</Link>
        </p>
      </form>
    </AuthLayout>
  )
}
