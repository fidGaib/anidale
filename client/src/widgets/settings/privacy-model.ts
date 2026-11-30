// Настройки приватности: значения как в схеме сервера (all / friends / nobody) и подписи к ним.

export type PrivacyKey = 'profile' | 'friends' | 'messages' | 'comments' | 'showOnline'

export type Option = { value: string; label: string }

const EVERYONE: Option = { value: 'all', label: 'Все пользователи' }
const FRIENDS: Option = { value: 'friends', label: 'Только друзья' }
const NOBODY: Option = { value: 'nobody', label: 'Никто' }

/** Настройки приватности: значения и подписи как в схеме сервера (all / friends / nobody). */
export const PRIVACY_ROWS: { key: PrivacyKey; label: string; hint: string; options: Option[] }[] = [
  {
    key: 'profile',
    label: 'Кто видит мою страницу и записи',
    hint: 'Остальные увидят только имя и фото и надпись «Это закрытый профиль».',
    options: [EVERYONE, FRIENDS],
  },
  {
    key: 'friends',
    label: 'Кто видит список моих друзей',
    hint: 'Списки друзей, подписок и подписчиков.',
    options: [EVERYONE, FRIENDS, { value: 'nobody', label: 'Только я' }],
  },
  {
    key: 'messages',
    label: 'Кто может писать мне сообщения',
    hint: 'Остальные увидят, что вы ограничили круг тех, кто может вам писать.',
    options: [EVERYONE, FRIENDS, NOBODY],
  },
  {
    key: 'comments',
    label: 'Кто может комментировать мои записи',
    hint: 'Уже оставленные комментарии останутся.',
    options: [EVERYONE, FRIENDS, NOBODY],
  },
  {
    key: 'showOnline',
    label: 'Показывать, когда я в сети',
    hint: 'Если скрыть, другие будут видеть «был(а) недавно».',
    options: [
      { value: 'true', label: 'Показывать «в сети» и время визита' },
      { value: 'false', label: 'Скрывать: «был(а) недавно»' },
    ],
  },
]

export type Settings = Record<PrivacyKey, string>

export const fromServer = (data?: {
  profile: string
  friends: string
  messages: string
  comments: string
  showOnline: boolean
}): Settings | null =>
  data
    ? {
        profile: data.profile,
        friends: data.friends,
        messages: data.messages,
        comments: data.comments,
        showOnline: String(data.showOnline),
      }
    : null

export const optionLabel = (key: PrivacyKey, value: string) =>
  PRIVACY_ROWS.find((r) => r.key === key)?.options.find((o) => o.value === value)?.label ?? ''
