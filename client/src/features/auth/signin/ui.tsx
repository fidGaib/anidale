import { useMutation } from '@apollo/client'
import { useState } from 'react'
import { SubmitHandler, useForm } from 'react-hook-form'
import { Link, useLocation } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { SocialButtons } from '@/features/auth/social'
import { LOGIN_TOTP, SIGNIN } from '@/shared/graphql/documents/auth'
import { ButtonUI } from '@/shared/ui/button/ui'
import Input from '@/shared/ui/input'

import cl from './styles.module.css'

interface InputValues {
  email: string
  pass: string
}

type LoggedIn = { id: number; login: string; avatar: string; email: string; isActivated: boolean }

export const FormSignin = () => {
  const { register, handleSubmit } = useForm<InputValues>()
  const [login, { error }] = useMutation(SIGNIN)
  const params = new URLSearchParams(useLocation().search)
  // После входа через соцсеть: нужен код 2FA или вход не удался
  const [ticket, setTicket] = useState(params.get('totp') ?? '')
  const socialError = params.get('social_error')
  const setRefreshData = useRefreshStore((state) => state.setRefreshData)

  const enter = (user: LoggedIn) => {
    setRefreshData(user)
    window.location.href = `/profile/${user.id}`
  }

  const onSubmit: SubmitHandler<InputValues> = async (variables) => {
    try {
      const { data } = await login({ variables, fetchPolicy: 'network-only' })
      const user = data?.login
      if (!user) return
      // Включён двухфакторный вход: нужен код из приложения
      if (user.totpTicket) setTicket(user.totpTicket)
      else enter(user)
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }

  if (ticket) return <TotpStep ticket={ticket} onDone={enter} onRestart={() => setTicket('')} />

  return (
    <div className={cl.container}>
      <form className={cl.form} onSubmit={handleSubmit(onSubmit)}>
        {(error || socialError) && <p>{error?.message ?? socialError}</p>}
        <Input {...register('email')} type='email' placeholder='E-mail...' required />
        <Input {...register('pass')} type='password' placeholder='Пароль...' required />
        <p className={cl.forgot}>
          <Link to='/forgot-password'>Забыли пароль?</Link>
        </p>
        <ButtonUI type='submit'>Войти</ButtonUI>
        <SocialButtons />
        <p className={cl.redirect}>
          Нет аккаунта? - <Link to={'/signup'}>Регистрация</Link>
        </p>
      </form>
    </div>
  )
}

/** Второй шаг входа: код из приложения-аутентификатора или код восстановления. */
const TotpStep = ({
  ticket,
  onDone,
  onRestart,
}: {
  ticket: string
  onDone: (user: LoggedIn) => void
  onRestart: () => void
}) => {
  const [code, setCode] = useState('')
  const [loginTotp, { loading, error }] = useMutation(LOGIN_TOTP)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      const { data } = await loginTotp({ variables: { ticket, code: code.trim() } })
      if (data?.loginTotp) onDone(data.loginTotp)
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }
  return (
    <div className={cl.container}>
      <form className={cl.form} onSubmit={(e) => void submit(e)}>
        <p>Введите 6-значный код из приложения-аутентификатора или один из кодов восстановления.</p>
        {error && <p>{error.message}</p>}
        <Input
          autoFocus
          value={code}
          onChange={(e) => setCode(e.target.value)}
          inputMode='text'
          autoComplete='one-time-code'
          placeholder='Код...'
          maxLength={14}
          required
        />
        <ButtonUI type='submit' disabled={loading || code.trim().length < 6}>
          Подтвердить
        </ButtonUI>
        <p className={cl.redirect}>
          <button type='button' className={cl.linkButton} onClick={onRestart}>
            Войти заново
          </button>
        </p>
      </form>
    </div>
  )
}
