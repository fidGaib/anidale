import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Чёрный список и приватность на подменённых ответах GraphQL и подменённом сокете:
 * тест не зависит от базы и сервера. Сами запреты проверяют Go-тесты (internal/privacy),
 * здесь — что клиент показывает и что отправляет.
 */
const me = {
  __typename: 'RefreshUser',
  id: 1,
  login: 'tester',
  avatar: '',
  email: 'tester@example.com',
  isActivated: true,
  isAdmin: false,
}

const user = (id: number, login: string, extra: Record<string, unknown> = {}) => ({
  __typename: 'User',
  id,
  login,
  avatar: '',
  status: '',
  city: '',
  work: '',
  education: '',
  about: '',
  website: '',
  birthDate: null,
  backgroundImage: '',
  ...extra,
})

const access = (extra: Record<string, unknown> = {}) => ({
  __typename: 'ProfileAccess',
  userId: 2,
  blocked: false,
  blockedByMe: false,
  canView: true,
  canSeeFriends: true,
  canMessage: true,
  canComment: true,
  canBefriend: true,
  showOnline: true,
  ...extra,
})

const profile = (id: number, login: string, extra: Record<string, unknown> = {}) => ({
  data: {
    getUser: user(id, login, extra),
    getFriendState: {
      __typename: 'FriendState',
      status: 'FRIEND',
      friendsCount: 3,
      subscribersCount: 1,
      subscriptionsCount: 0,
    },
    photosCount: 0,
    videosCount: 0,
  },
})

type Sent = { operationName?: string; variables?: Record<string, unknown> }

interface Mock {
  sent: Sent[]
  access?: Record<string, unknown>
  presence?: Record<string, unknown>
  privacy?: Record<string, unknown>
  blacklist?: unknown[]
  profile?: Record<string, unknown>
}

/** Подменяет операции по имени; всё остальное — пустой ответ, без похода на настоящий сервер. */
const mockGraphql = async (page: Page, m: Mock) => {
  await page.routeWebSocket(/\/ws/, () => {
    // Сокет «подключён», но молчит: события присутствия не нужны
  })
  await page.route('**/graphql', async (route: Route) => {
    let body: Sent = {}
    try {
      body = JSON.parse(route.request().postData() ?? '')
    } catch {
      // multipart — не наш случай
    }
    const op = body.operationName ?? ''
    if (/^(BLOCK_USER|UNBLOCK_USER|UPDATE_PRIVACY|SUBSCRIBE)$/.test(op)) m.sent.push(body)
    const payloads: Record<string, () => unknown> = {
      REFRESH: () => ({ data: { refresh: me } }),
      PROFILE: () =>
        profile(Number(body.variables?.id ?? 2), Number(body.variables?.id) === 1 ? 'tester' : 'neighbor', m.profile),
      PROFILE_ACCESS: () => ({ data: { getProfileAccess: access(m.access) } }),
      PRESENCE: () => ({
        data: {
          getPresence: { __typename: 'Presence', online: false, lastSeenAt: null, hidden: false, ...m.presence },
        },
      }),
      BLOCK_USER: () => ({ data: { blockUser: access({ blockedByMe: true, canMessage: false, canBefriend: false }) } }),
      UNBLOCK_USER: () => ({ data: { unblockUser: access() } }),
      PRIVACY_SETTINGS: () => ({
        data: {
          getPrivacy: {
            __typename: 'PrivacySettings',
            profile: 'all',
            friends: 'all',
            messages: 'all',
            comments: 'all',
            showOnline: true,
            ...m.privacy,
          },
        },
      }),
      UPDATE_PRIVACY: () => {
        const input = (body.variables?.input ?? {}) as Record<string, unknown>
        m.privacy = { ...m.privacy, ...input }
        const settings = payloads.PRIVACY_SETTINGS() as { data: { getPrivacy: unknown } }
        return { data: { updatePrivacy: settings.data.getPrivacy } }
      },
      BLACKLIST: () => ({ data: { getBlacklist: m.blacklist ?? [] } }),
    }
    const payload = payloads[op]?.() ?? { data: null }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
  })
}

const watchErrors = (page: Page) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  return errors
}

test('профиль: «Заблокировать» в меню, затем «Разблокировать»', async ({ page }) => {
  const errors = watchErrors(page)
  const m: Mock = { sent: [] }
  await mockGraphql(page, m)
  await page.goto('/profile/2')

  await expect(page.getByRole('heading', { name: 'neighbor' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Написать сообщение' })).toBeVisible()

  await page.getByTitle('Действия').click()
  await page.getByText('Заблокировать', { exact: true }).click()
  expect(m.sent[0]).toMatchObject({ operationName: 'BLOCK_USER', variables: { userId: 2 } })

  // Заблокировали: писать и дружить нельзя, вместо кнопок — «Разблокировать»
  await expect(page.getByRole('button', { name: 'Написать сообщение' })).toBeHidden()
  await expect(page.getByRole('button', { name: 'Подписаться' })).toBeHidden()
  await page.getByRole('button', { name: 'Разблокировать' }).click()
  expect(m.sent[1]).toMatchObject({ operationName: 'UNBLOCK_USER', variables: { userId: 2 } })
  await expect(page.getByRole('button', { name: 'Написать сообщение' })).toBeVisible()

  expect(errors).toEqual([])
})

test('профиль: заблокировавший видит заглушку «Пользователь ограничил доступ»', async ({ page }) => {
  const errors = watchErrors(page)
  await mockGraphql(page, {
    sent: [],
    access: {
      blocked: true,
      canView: false,
      canMessage: false,
      canComment: false,
      canBefriend: false,
      canSeeFriends: false,
    },
  })
  await page.goto('/profile/2')

  const stub = page.getByTestId('profile-restricted')
  await expect(stub).toContainText('Пользователь ограничил доступ к своей странице')
  await expect(page.getByRole('heading', { name: 'neighbor' })).toBeVisible()
  // Ни стены, ни счётчиков, ни кнопок связи
  await expect(page.getByText('подписчики')).toBeHidden()
  await expect(page.getByRole('button', { name: 'Написать сообщение' })).toBeHidden()
  await expect(page.getByRole('button', { name: 'Подписаться' })).toBeHidden()
  // Заблокировать в ответ можно
  await page.getByTitle('Действия').click()
  await expect(page.getByText('Заблокировать', { exact: true })).toBeVisible()

  expect(errors).toEqual([])
})

test('профиль: закрытая страница и скрытое «в сети»', async ({ page }) => {
  const errors = watchErrors(page)
  await mockGraphql(page, {
    sent: [],
    access: { canView: false, canSeeFriends: false, canComment: false, showOnline: false },
    presence: { hidden: true },
  })
  await page.goto('/profile/2')

  await expect(page.getByTestId('profile-restricted')).toContainText('Это закрытый профиль')
  await expect(page.getByText('был(а) недавно')).toBeVisible()
  // Подписаться на закрытую страницу можно — так становятся друзьями
  await expect(page.getByRole('button', { name: 'Удалить из друзей' })).toBeVisible()

  expect(errors).toEqual([])
})

test('настройки: приватность меняется по строкам', async ({ page }) => {
  const errors = watchErrors(page)
  const m: Mock = { sent: [] }
  await mockGraphql(page, m)
  await page.goto('/settings?section=privacy')

  await expect(page.getByRole('heading', { name: 'Приватность' })).toBeVisible()
  const messagesRow = page.getByTestId('settings-row').filter({ hasText: 'Кто может писать мне сообщения' })
  await expect(messagesRow).toContainText('Все пользователи')

  await page.getByRole('button', { name: 'Изменить: Кто может писать мне сообщения' }).click()
  await page.getByRole('radio', { name: 'Только друзья' }).check()
  await page.getByRole('button', { name: 'Сохранить' }).click()
  await expect(messagesRow).toContainText('Только друзья')
  await expect(messagesRow).toContainText('Сохранено')
  expect(m.sent[0]).toMatchObject({ operationName: 'UPDATE_PRIVACY', variables: { input: { messages: 'friends' } } })

  // «В сети» — булево значение, а не строка
  await page.getByRole('button', { name: 'Изменить: Показывать, когда я в сети' }).click()
  await page.getByRole('radio', { name: 'Скрывать: «был(а) недавно»' }).check()
  await page.getByRole('button', { name: 'Сохранить' }).click()
  expect(m.sent[1]).toMatchObject({ variables: { input: { showOnline: false } } })
  await expect(page.getByTestId('settings-row').filter({ hasText: 'Показывать, когда я в сети' })).toContainText(
    'Скрывать',
  )

  expect(errors).toEqual([])
})

test('настройки: чёрный список и «Разблокировать»', async ({ page }) => {
  const errors = watchErrors(page)
  const m: Mock = { sent: [], blacklist: [user(2, 'neighbor'), user(3, 'troll')] }
  await mockGraphql(page, m)
  await page.goto('/settings')

  const menu = page.getByRole('navigation', { name: 'Разделы настроек' })
  await menu.getByRole('button', { name: /Чёрный список/ }).click()
  await expect(page).toHaveURL(/section=blacklist/)
  await expect(page.getByTestId('blacklist-row')).toHaveCount(2)
  await expect(page.getByRole('link', { name: 'troll' })).toHaveAttribute('href', '/profile/3')

  await page.getByRole('button', { name: 'Разблокировать troll' }).click()
  expect(m.sent[0]).toMatchObject({ operationName: 'UNBLOCK_USER', variables: { userId: 3 } })
  await expect(page.getByTestId('blacklist-row')).toHaveCount(1)
  await page.getByRole('button', { name: 'Разблокировать neighbor' }).click()
  await expect(page.getByText('Список пуст')).toBeVisible()

  expect(errors).toEqual([])
})
