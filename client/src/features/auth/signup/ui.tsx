import { useMutation } from '@apollo/client'
import { useState } from 'react'
import { SubmitHandler, useForm } from 'react-hook-form'
import { Link, useLocation } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { SocialButtons, SocialSignupStep } from '@/features/auth/social'
import { REGISTRATION } from '@/shared/graphql/documents/auth'
import { isPasswordReady, PASSWORD_MIN } from '@/shared/lib/password'
import { Btn } from '@/shared/ui/btn'
import Input from '@/shared/ui/input'
import { PasswordMeter } from '@/shared/ui/password-meter'

import cl from '../form.module.css'

interface InputValues {
  email: string
  pass: string
  pass2: string
  consent: boolean
}

export const FormSignup = () => {
  const {
    register,
    handleSubmit,
    watch,
    formState: { errors },
  } = useForm<InputValues>()

  const setRefreshData = useRefreshStore((state) => state.setRefreshData)
  const [REG, { data, error }] = useMutation(REGISTRATION)
  const email = watch('email') ?? ''
  const pass = watch('pass') ?? ''
  const consent = watch('consent') ?? false
  const social = new URLSearchParams(useLocation().search).get('social')
  // Пришли со входа через соцсеть без аккаунта — сначала короткий шаг; «по почте» открывает обычную форму
  const [byEmail, setByEmail] = useState(false)
  const canSubmit = isPasswordReady(pass, [email]) && consent
  const onSubmit: SubmitHandler<InputValues> = ({ email, pass, pass2, consent }) => {
    REG({ variables: { email, pass, pass2, consent }, fetchPolicy: 'network-only' })
  }
  if (data?.registration) {
    setRefreshData(data?.registration)
    window.location.href = `/profile/${data?.registration.id}`
  }
  if ((social === 'vk' || social === 'telegram') && !byEmail) {
    return <SocialSignupStep provider={social} formClass={cl} onEmailSignup={() => setByEmail(true)} />
  }
  return (
    <form className={cl.form} onSubmit={handleSubmit(onSubmit)}>
      <header className={cl.head}>
        <h1 className={cl.title}>Регистрация</h1>
        <p className={cl.subtitle}>Создайте аккаунт — это займёт минуту</p>
      </header>
      {error && <p className={cl.error}>{error.message}</p>}
      <label className={cl.field}>
        <span className={cl.label}>Почта</span>
        <Input
          {...register('email', { required: 'Введите почту' })}
          className={`input ${cl.input}`}
          type='email'
          autoComplete='email'
          placeholder='you@example.com'
        />
      </label>
      {errors.email && <p className={cl.fieldError}>{errors.email.message}</p>}
      <label className={cl.field}>
        <span className={cl.label}>Пароль</span>
        <Input
          {...register('pass', {
            required: 'Введите пароль',
            minLength: { value: PASSWORD_MIN, message: `Пароль должен быть не короче ${PASSWORD_MIN} символов` },
          })}
          className={`input ${cl.input}`}
          type='password'
          autoComplete='new-password'
          placeholder={`Не короче ${PASSWORD_MIN} символов`}
        />
      </label>
      <PasswordMeter password={pass} userInputs={[email]} />
      {errors.pass && <p className={cl.fieldError}>{errors.pass.message}</p>}
      <label className={cl.field}>
        <span className={cl.label}>Повторите пароль</span>
        <Input
          {...register('pass2', {
            validate: (value, formValues) => value === formValues.pass || 'Пароли не совпадают',
          })}
          className={`input ${cl.input}`}
          type='password'
          autoComplete='new-password'
          placeholder='Ещё раз'
        />
      </label>
      {errors.pass2 && <p className={cl.fieldError}>{errors.pass2.message}</p>}
      {/* Согласие — отдельной галочкой, не отмеченной заранее (152-ФЗ) */}
      <label className={cl.consent}>
        <input type='checkbox' {...register('consent', { required: 'Нужно согласие на обработку данных' })} />
        <span>
          Даю{' '}
          <Link to='/consent' target='_blank'>
            согласие на обработку персональных данных
          </Link>{' '}
          и подтверждаю, что ознакомился(-ась) с{' '}
          <Link to='/privacy' target='_blank'>
            политикой обработки персональных данных
          </Link>
        </span>
      </label>
      {errors.consent && <p className={cl.fieldError}>{errors.consent.message}</p>}
      <Btn variant='primary' block className={cl.submit} type='submit' disabled={!canSubmit}>
        Создать аккаунт
      </Btn>
      <SocialButtons consent={consent} disabled={!consent} />
      <p className={cl.footer}>
        Уже есть аккаунт? <Link to='/signin'>Войти</Link>
      </p>
    </form>
  )
}
