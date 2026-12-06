import { API_URL } from '@/shared/config'

export type SocialMode = 'login' | 'link'

/** Адрес входа через ВК: сервер уводит на id.vk.com и возвращает обратно. */
export const vkStartUrl = (mode: SocialMode, consent: boolean) =>
  `${API_URL}/api/auth/vk/start?mode=${mode}&consent=${consent ? 1 : 0}`

const TG_KEY = 'anidale:telegram-auth'

/** Адрес oauth.telegram.org: Telegram вернёт на /auth/telegram с данными в #tgAuthResult. */
export const telegramStartUrl = (botId: string, origin: string) =>
  'https://oauth.telegram.org/auth?' +
  new URLSearchParams({ bot_id: botId, origin, request_access: 'write', return_to: `${origin}/auth/telegram` }).toString()

/** Режим и согласие переживают уход на Telegram в sessionStorage. */
export const rememberTelegram = (mode: SocialMode, consent: boolean) =>
  sessionStorage.setItem(TG_KEY, JSON.stringify({ mode, consent }))

export const recallTelegram = (): { mode: SocialMode; consent: boolean } => {
  try {
    const v = JSON.parse(sessionStorage.getItem(TG_KEY) ?? '{}') as { mode?: SocialMode; consent?: boolean }
    sessionStorage.removeItem(TG_KEY)
    return { mode: v.mode === 'link' ? 'link' : 'login', consent: Boolean(v.consent) }
  } catch {
    return { mode: 'login', consent: false }
  }
}

/** Данные из #tgAuthResult=… (base64 JSON) или null. */
export const parseTelegramHash = (hash: string): string | null => {
  const raw = new URLSearchParams(hash.replace(/^#/, '')).get('tgAuthResult')
  if (!raw) return null
  try {
    const b64 = raw.replace(/-/g, '+').replace(/_/g, '/')
    const bytes = Uint8Array.from(atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4)), (c) => c.charCodeAt(0))
    const json = new TextDecoder().decode(bytes)
    JSON.parse(json)
    return json
  } catch {
    return null
  }
}
