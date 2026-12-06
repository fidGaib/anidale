import { useMutation } from '@apollo/client'
import { useState } from 'react'
import { SubmitHandler, useForm } from 'react-hook-form'
import { Link, useLocation } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { SocialButtons } from '@/features/auth/social'
import { LOGIN_TOTP, SIGNIN } from '@/shared/graphql/documents/auth'
import { Btn } from '@/shared/ui/btn'
import Input from '@/shared/ui/input'

import cl from '../form.module.css'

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
    <form className={cl.form} onSubmit={handleSubmit(onSubmit)}>
      <header className={cl.head}>
        <h1 className={cl.title}>Вход</h1>
        <p className={cl.subtitle}>С возвращением! Войдите, чтобы продолжить</p>
      </header>
      {(error || socialError) && <p className={cl.error}>{error?.message ?? socialError}</p>}
      <label className={cl.field}>
        <span className={cl.label}>Почта</span>
        <Input {...register('email')} className={`input ${cl.input}`} type='email' autoComplete='email' placeholder='you@example.com' required />
      </label>
      <label className={cl.field}>
        <span className={cl.labelRow}>
          <span className={cl.label}>Пароль</span>
          <Link className={cl.link} to='/forgot-password'>
            Забыли пароль?
          </Link>
        </span>
        <Input {...register('pass')} className={`input ${cl.input}`} type='password' autoComplete='current-password' placeholder='Ваш пароль' required />
      </label>
      <Btn variant='primary' block className={cl.submit} type='submit'>
        Войти
      </Btn>
      <SocialButtons />
      <p className={cl.footer}>
        Нет аккаунта? <Link to='/signup'>Зарегистрироваться</Link>
      </p>
    </form>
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
    <form className={cl.form} onSubmit={(e) => void submit(e)}>
      <header className={cl.head}>
        <h1 className={cl.title}>Код подтверждения</h1>
        <p className={cl.subtitle}>
          Введите 6-значный код из приложения-аутентификатора или один из кодов восстановления
        </p>
      </header>
      {error && <p className={cl.error}>{error.message}</p>}
      <Input
        autoFocus
        className={`input ${cl.input}`}
        value={code}
        onChange={(e) => setCode(e.target.value)}
        inputMode='text'
        autoComplete='one-time-code'
        placeholder='123456'
        maxLength={14}
        aria-label='Код'
        required
      />
      <Btn variant='primary' block className={cl.submit} type='submit' disabled={loading || code.trim().length < 6}>
        Подтвердить
      </Btn>
      <p className={cl.footer}>
        <button type='button' className={cl.linkButton} onClick={onRestart}>
          Войти заново
        </button>
      </p>
    </form>
  )
}
