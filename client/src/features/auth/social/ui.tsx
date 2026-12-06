import { useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { SOCIAL_CONFIG } from '@/shared/graphql/documents/social'

import { SocialMode, rememberTelegram, telegramStartUrl, vkStartUrl } from './model'
import cl from './ui.module.css'

const VkIcon = () => (
  <svg viewBox='0 0 24 24' aria-hidden='true' className={cl.icon}>
    <path
      fill='currentColor'
      d='M12.8 17.5c-5.5 0-8.6-3.8-8.8-10h2.8c.1 4.6 2.1 6.5 3.7 6.9V7.5h2.6v4c1.6-.2 3.3-2 3.8-4h2.6c-.4 2.5-2.2 4.3-3.5 5 1.3.6 3.4 2.2 4.2 5h-2.9c-.6-1.9-2.1-3.3-4.2-3.5v3.5h-.3Z'
    />
  </svg>
)

const TelegramIcon = () => (
  <svg viewBox='0 0 24 24' aria-hidden='true' className={cl.icon}>
    <path
      fill='currentColor'
      d='M20.7 4.3 3.4 11c-1.2.5-1.2 1.2-.2 1.5l4.4 1.4 1.7 5.2c.2.6.4.8.8.8s.6-.2.9-.5l2.2-2.1 4.6 3.4c.8.5 1.4.2 1.6-.8l3-14.1c.3-1.2-.5-1.8-1.3-1.5ZM9.4 14.2l-.4 4-1.3-4.2 9.9-6.3-8.2 6.5Z'
    />
  </svg>
)

/**
 * Кнопки «ВКонтакте» и «Telegram» с разделителем «или». Вход через соцсеть одним нажатием: если аккаунта
 * ещё нет, сервер сразу создаёт его. Согласие на обработку данных — само нажатие, о чём сказано под кнопками.
 * mode = 'link' — привязка в настройках (вошедший пользователь, согласие уже дано).
 */
export const SocialButtons = ({ mode = 'login' }: { mode?: SocialMode }) => {
  const { data } = useQuery(SOCIAL_CONFIG, { fetchPolicy: 'cache-first' })
  const vk = data?.socialConfig.vk
  const botId = data?.socialConfig.telegramBotId
  if (!vk && !botId) return null
  return (
    <div className={cl.social}>
      <span className={cl.or}>{mode === 'link' ? 'Привязать' : 'или'}</span>
      <div className={cl.buttons}>
        {vk && (
          <a className={`${cl.button} ${cl.vk}`} href={vkStartUrl(mode, true)}>
            <VkIcon />
            ВКонтакте
          </a>
        )}
        {botId && (
          <button
            type='button'
            className={`${cl.button} ${cl.telegram}`}
            onClick={() => {
              rememberTelegram(mode, true)
              window.location.href = telegramStartUrl(botId, window.location.origin)
            }}
          >
            <TelegramIcon />
            Telegram
          </button>
        )}
      </div>
      {mode !== 'link' && (
        <span className={cl.hint}>
          Входя через соцсеть впервые, вы даёте{' '}
          <Link to='/consent' target='_blank'>
            согласие на обработку персональных данных
          </Link>{' '}
          и принимаете{' '}
          <Link to='/privacy' target='_blank'>
            политику их обработки
          </Link>
        </span>
      )}
    </div>
  )
}

/**
 * Вход через соцсеть, а аккаунта ещё нет: короткий шаг «согласие → создать аккаунт».
 * Кнопка повторяет вход уже с согласием — сервер создаёт аккаунт без пароля.
 */
export const SocialSignupStep = ({
  provider,
  formClass,
  onEmailSignup,
}: {
  provider: 'vk' | 'telegram'
  /** Классы формы входа/регистрации, чтобы шаг выглядел как остальные. */
  formClass: Record<string, string>
  onEmailSignup: () => void
}) => {
  const [consent, setConsent] = useState(false)
  const { data } = useQuery(SOCIAL_CONFIG, { fetchPolicy: 'cache-first' })
  const botId = data?.socialConfig.telegramBotId
  const f = formClass
  const name = provider === 'vk' ? 'ВКонтакте' : 'Telegram'
  const go = () => {
    if (provider === 'vk') {
      window.location.href = vkStartUrl('login', true)
    } else if (botId) {
      rememberTelegram('login', true)
      window.location.href = telegramStartUrl(botId, window.location.origin)
    }
  }
  return (
    <div className={f.form}>
      <header className={f.head}>
        <h1 className={f.title}>Новый аккаунт</h1>
        <p className={f.subtitle}>
          Аккаунта, привязанного к {name}, у нас ещё нет. Создадим его — пароль не понадобится, входить можно будет
          через {name}.
        </p>
      </header>
      <label className={f.consent}>
        <input type='checkbox' checked={consent} onChange={(e) => setConsent(e.target.checked)} />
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
      <button
        type='button'
        className={`${cl.button} ${provider === 'vk' ? cl.vk : cl.telegram} ${cl.wide}`}
        disabled={!consent || (provider === 'telegram' && !botId)}
        onClick={go}
      >
        {provider === 'vk' ? <VkIcon /> : <TelegramIcon />}
        Создать аккаунт через {name}
      </button>
      <p className={f.footer}>
        <button type='button' className={f.linkButton} onClick={onEmailSignup}>
          Зарегистрироваться по почте
        </button>
        {' · '}
        <Link to='/signin'>Войти</Link>
      </p>
    </div>
  )
}
