import { useQuery } from '@apollo/client'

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
 * Кнопки «ВКонтакте» и «Telegram» с разделителем «или». consent — согласие на обработку данных уже дано
 * (нужно, если аккаунта ещё нет); disabled — кнопки неактивны (на регистрации до галочки).
 */
export const SocialButtons = ({
  mode = 'login',
  consent = false,
  disabled = false,
}: {
  mode?: SocialMode
  consent?: boolean
  disabled?: boolean
}) => {
  const { data } = useQuery(SOCIAL_CONFIG, { fetchPolicy: 'cache-first' })
  const vk = data?.socialConfig.vk
  const botId = data?.socialConfig.telegramBotId
  if (!vk && !botId) return null
  return (
    <div className={cl.social}>
      <span className={cl.or}>{mode === 'link' ? 'Привязать' : 'или'}</span>
      <div className={cl.buttons}>
        {vk && (
          <a
            className={`${cl.button} ${cl.vk} ${disabled ? cl.disabled : ''}`}
            href={disabled ? undefined : vkStartUrl(mode, consent)}
            aria-disabled={disabled}
          >
            <VkIcon />
            ВКонтакте
          </a>
        )}
        {botId && (
          <button
            type='button'
            className={`${cl.button} ${cl.telegram}`}
            disabled={disabled}
            onClick={() => {
              rememberTelegram(mode, consent)
              window.location.href = telegramStartUrl(botId, window.location.origin)
            }}
          >
            <TelegramIcon />
            Telegram
          </button>
        )}
      </div>
      {disabled && <span className={cl.hint}>Отметьте согласие, чтобы войти через соцсеть</span>}
    </div>
  )
}
