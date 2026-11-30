import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Раздел «Уведомления» в настройках на подменённых ответах GraphQL:
 * тест не зависит от базы и ничего не меняет у настоящих пользователей.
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

type Sent = { operationName?: string; variables?: Record<string, unknown> }

/** Настройки «на сервере»: мутации меняют их, запрос возвращает текущие. */
const mockGraphql = async (page: Page, sent: Sent[], options: { failType?: string } = {}) => {
  const settings: Record<string, boolean> = {
    like: true,
    comment: true,
    repost: true,
    episode: false,
    track: true,
    community_request: true,
    community_suggest: true,
    community_accept: true,
    community_invite: true,
    // Вид, для которого у клиента ещё нет подписи: показывается в «Другом»
    future_kind: true,
  }
  await page.route('**/graphql', async (route: Route) => {
    let body: Sent = {}
    try {
      body = JSON.parse(route.request().postData() ?? '')
    } catch {
      // не JSON — такие операции тест не трогает
    }
    const op = body.operationName
    let payload: unknown = { data: null }
    if (op === 'REFRESH') payload = { data: { refresh: me } }
    if (op === 'UNREAD_NOTIFICATIONS') payload = { data: { unreadNotificationsCount: 0 } }
    if (op === 'NOTIFICATION_SETTINGS') {
      payload = {
        data: {
          notificationSettings: Object.entries(settings).map(([type, enabled]) => ({
            __typename: 'NotificationSetting',
            type,
            enabled,
          })),
        },
      }
    }
    if (op === 'SET_NOTIFICATION_SETTING') {
      sent.push(body)
      const type = String(body.variables?.type)
      const enabled = Boolean(body.variables?.enabled)
      if (type === options.failType) {
        payload = { errors: [{ message: 'Сервер недоступен' }], data: null }
      } else {
        settings[type] = enabled
        payload = { data: { setNotificationSetting: { __typename: 'NotificationSetting', type, enabled } } }
      }
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
  })
}

test('настройки уведомлений: группы, переключатели, сохранение', async ({ page }) => {
  const errors: string[] = []
  const sent: Sent[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await mockGraphql(page, sent)

  await page.goto('/settings')
  const menu = page.getByRole('navigation', { name: 'Разделы настроек' })
  await menu.getByRole('button', { name: /Уведомления/ }).click()
  await expect(page).toHaveURL(/section=notifications/)
  await expect(page.getByRole('heading', { name: 'Уведомления' })).toBeVisible()

  // Каждый вид — в своей группе
  const posts = page.getByRole('group', { name: 'Записи' })
  await expect(posts.getByRole('switch')).toHaveCount(3)
  await expect(page.getByRole('group', { name: 'Сообщества' }).getByRole('switch')).toHaveCount(4)
  await expect(page.getByRole('group', { name: 'Другое' }).getByRole('switch', { name: 'future_kind' })).toBeVisible()
  await expect(page.getByTestId('notification-setting')).toHaveCount(10)

  // Значения с сервера
  const likes = page.getByRole('switch', { name: 'Отметки «Нравится»' })
  const episodes = page.getByRole('switch', { name: 'Новые серии' })
  await expect(likes).toHaveAttribute('aria-checked', 'true')
  await expect(episodes).toHaveAttribute('aria-checked', 'false')

  // Выключаем лайки, включаем серии
  await likes.click()
  await expect(likes).toHaveAttribute('aria-checked', 'false')
  await episodes.click()
  await expect(episodes).toHaveAttribute('aria-checked', 'true')
  expect(sent.map((s) => s.variables)).toEqual([
    { type: 'like', enabled: false },
    { type: 'episode', enabled: true },
  ])

  // После перезагрузки — сохранённое состояние
  await page.reload()
  await expect(page.getByRole('switch', { name: 'Отметки «Нравится»' })).toHaveAttribute('aria-checked', 'false')
  await expect(page.getByRole('switch', { name: 'Новые серии' })).toHaveAttribute('aria-checked', 'true')

  expect(errors).toEqual([])
})

test('настройки уведомлений: ошибка сохранения возвращает переключатель', async ({ page }) => {
  const sent: Sent[] = []
  await mockGraphql(page, sent, { failType: 'comment' })

  await page.goto('/settings?section=notifications')
  const comments = page.getByRole('switch', { name: 'Комментарии' })
  await expect(comments).toHaveAttribute('aria-checked', 'true')
  await comments.click()
  await expect(page.getByText('Сервер недоступен')).toBeVisible()
  await expect(comments).toHaveAttribute('aria-checked', 'true')
  expect(sent).toHaveLength(1)
})
