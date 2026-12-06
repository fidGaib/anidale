import { useMutation, useQuery } from '@apollo/client'
import { useLocation } from 'react-router-dom'

import { rememberTelegram, telegramStartUrl, vkStartUrl } from '@/features/auth/social'
import { LOGIN_METHODS, SOCIAL_CONFIG, UNLINK_ACCOUNT } from '@/shared/graphql/documents/social'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const TITLES: Record<string, string> = { vk: 'ВКонтакте', telegram: 'Telegram' }

/** Строки «ВКонтакте» и «Telegram»: привязать для входа или отвязать. */
export const LinkedAccountsRows = () => {
  const { data: config } = useQuery(SOCIAL_CONFIG, { fetchPolicy: 'cache-first' })
  const { data, refetch } = useQuery(LOGIN_METHODS, { fetchPolicy: 'cache-and-network' })
  const [unlink, unlinking] = useMutation(UNLINK_ACCOUNT)
  const params = new URLSearchParams(useLocation().search)
  const linkedNow = params.get('linked')
  const socialError = params.get('social_error')

  const providers = [
    config?.socialConfig.vk ? 'vk' : '',
    config?.socialConfig.telegramBotId ? 'telegram' : '',
  ].filter(Boolean)
  if (providers.length === 0) return null
  const linked = data?.loginMethods.linked ?? []

  const link = (provider: string) => {
    if (provider === 'vk') window.location.href = vkStartUrl('link', false)
    else if (config?.socialConfig.telegramBotId) {
      rememberTelegram('link', false)
      window.location.href = telegramStartUrl(config.socialConfig.telegramBotId, window.location.origin)
    }
  }

  return (
    <>
      {providers.map((provider) => {
        const account = linked.find((a) => a.provider === provider)
        return (
          <div className={cl.row} key={provider}>
            <div className={cl.rowLabel}>{TITLES[provider]}</div>
            <div className={cl.rowValue}>
              <div className={account ? '' : cl.muted}>{account ? account.name || 'Привязан' : 'Не привязан'}</div>
              <div className={cl.rowHint}>
                {linkedNow === provider ? (
                  <span className={cl.success}>Привязан — теперь можно входить через {TITLES[provider]}.</span>
                ) : account ? (
                  'Можно входить без пароля.'
                ) : (
                  'Привяжите, чтобы входить в один клик.'
                )}
              </div>
            </div>
            {account ? (
              <Btn
                variant='ghost'
                className={cl.editBtn}
                disabled={unlinking.loading}
                onClick={() => {
                  if (!window.confirm(`Отвязать ${TITLES[provider]}?`)) return
                  void unlink({ variables: { provider } })
                    .then(() => refetch())
                    .catch(() => undefined)
                }}
              >
                Отвязать
              </Btn>
            ) : (
              <Btn variant='ghost' className={cl.editBtn} onClick={() => link(provider)}>
                Привязать
              </Btn>
            )}
          </div>
        )
      })}
      {(socialError || unlinking.error) && <FormError>{unlinking.error?.message ?? socialError}</FormError>}
    </>
  )
}

/** Есть ли у аккаунта пароль: аккаунт из ВКонтакте или Telegram может быть без него. Пока неизвестно — считаем, что есть. */
export const useHasPassword = () => {
  const { data, refetch } = useQuery(LOGIN_METHODS, { fetchPolicy: 'cache-and-network' })
  return { hasPassword: data?.loginMethods.hasPassword ?? true, refetch }
}
