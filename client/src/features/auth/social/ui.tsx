import { useQuery } from '@apollo/client'

import { SOCIAL_CONFIG } from '@/shared/graphql/documents/social'

import { SocialMode, rememberTelegram, telegramStartUrl, vkStartUrl } from './model'
import cl from './ui.module.css'

/**
 * Кнопки «ВКонтакте» и «Telegram». consent — согласие на обработку данных уже дано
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
      <span className={cl.or}>{mode === 'link' ? 'Привязать' : 'или войти через'}</span>
      <div className={cl.buttons}>
        {vk && (
          <a
            className={`${cl.button} ${cl.vk} ${disabled ? cl.disabled : ''}`}
            href={disabled ? undefined : vkStartUrl(mode, consent)}
            aria-disabled={disabled}
          >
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
            Telegram
          </button>
        )}
      </div>
    </div>
  )
}
