import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Безопасность аккаунта на подменённых ответах GraphQL: активные сеансы и удаление аккаунта.
 * Тест не зависит от базы и ничего не меняет у настоящих пользователей.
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

const now = Date.now()
const session = (id: number, extra: Record<string, unknown>) => ({
  __typename: 'UserSession',
  id,
  mobile: false,
  createdAt: now - 3 * 86_400_000,
  lastActiveAt: now - 2 * 60_000,
  current: false,
  ...extra,
})

const allSessions = [
  session(10, { browser: 'Chrome 120', os: 'Windows', ip: '93.184.*.*', current: true }),
  session(11, {
    browser: 'Safari 17',
    os: 'iPhone, iOS 17',
    ip: '2a02:6b8:*',
    mobile: true,
    lastActiveAt: now - 40 * 60_000,
  }),
  session(12, { browser: 'Firefox 121', os: 'Linux', ip: '10.0.*.*', lastActiveAt: now - 5 * 86_400_000 }),
]

type Sent = { operationName?: string; variables?: Record<string, unknown> }

const mockGraphql = async (page: Page, sent: Sent[]) => {
  let sessions = [...allSessions]
  let deleted = false
  await page.route('**/graphql', async (route: Route) => {
    let body: Sent = {}
    try {
      body = JSON.parse(route.request().postData() ?? '')
    } catch {
      // multipart — такие операции тест не трогает
    }
    const op = body.operationName
    const v = body.variables ?? {}
    let payload: unknown = null
    if (op === 'REFRESH') payload = { data: { refresh: deleted ? null : me } }
    if (op === 'PROFILE') payload = { data: { getUser: null } }
    if (op === 'SESSIONS') payload = { data: { sessions } }
    if (op === 'END_SESSION') {
      sent.push(body)
      sessions = sessions.filter((s) => s.id !== v.id)
      payload = { data: { endSession: true } }
    }
    if (op === 'END_OTHER_SESSIONS') {
      sent.push(body)
      const ended = sessions.filter((s) => !s.current).length
      sessions = sessions.filter((s) => s.current)
      payload = { data: { endOtherSessions: ended } }
    }
    if (op === 'DELETE_ACCOUNT') {
      sent.push(body)
      deleted = v.pass === 'right-password'
      payload = deleted
        ? { data: { deleteAccount: now + 7 * 86_400_000 } }
        : { data: null, errors: [{ message: 'Пароль указан неверно', path: ['deleteAccount'] }] }
    }
    if (!payload) {
      // Остальное (уведомления, счётчики) здесь не нужно: пустой ответ вместо настоящего сервера
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: null }) })
      return
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
  })
}

test('безопасность: список сеансов, «Завершить» и «Завершить все, кроме текущего»', async ({ page }) => {
  const errors: string[] = []
  const sent: Sent[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await mockGraphql(page, sent)

  await page.goto('/settings?section=security')

  const list = page.getByRole('list', { name: 'Активные сеансы' })
  const rows = list.getByTestId('session')
  await expect(rows).toHaveCount(3)
  // Текущий первым, с пометкой и без кнопки «Завершить»
  await expect(rows.first()).toContainText('Chrome 120, Windows')
  await expect(rows.first()).toContainText('Текущий сеанс')
  await expect(rows.first()).toContainText('IP 93.184.*.*')
  await expect(rows.first().getByRole('button')).toHaveCount(0)
  await expect(rows.nth(1)).toContainText('Safari 17, iPhone, iOS 17')
  await expect(rows.nth(1)).toContainText('активность: 40 мин. назад')

  await page.getByRole('button', { name: 'Завершить сеанс: Safari 17, iPhone, iOS 17' }).click()
  await expect(rows).toHaveCount(2)
  await expect(page.getByText('Сеанс завершён.')).toBeVisible()
  expect(sent[0]).toMatchObject({ operationName: 'END_SESSION', variables: { id: 11 } })

  await page.getByRole('button', { name: 'Завершить все сеансы, кроме текущего' }).click()
  await expect(rows).toHaveCount(1)
  await expect(page.getByText('Завершено сеансов: 1.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Завершить все сеансы, кроме текущего' })).toBeDisabled()
  expect(sent[1]?.operationName).toBe('END_OTHER_SESSIONS')

  expect(errors).toEqual([])
})

test('безопасность: удаление аккаунта с паролем и сроком восстановления', async ({ page }) => {
  const errors: string[] = []
  const sent: Sent[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await mockGraphql(page, sent)

  await page.goto('/settings?section=security')
  await page.getByRole('button', { name: 'Удалить: Удалить аккаунт' }).click()

  // Предупреждение: что удалится, что останется и как отменить
  await expect(page.getByText('Что произойдёт')).toBeVisible()
  await expect(page.getByText(/«Удалённый пользователь»/)).toBeVisible()
  await expect(page.getByText(/просто войдите в аккаунт/)).toBeVisible()

  const submit = page.getByRole('button', { name: 'Удалить аккаунт' })
  await expect(submit).toBeDisabled()
  await page.getByLabel('Пароль от аккаунта').fill('wrong')
  await submit.click()
  await expect(page.getByText('Пароль указан неверно')).toBeVisible()

  await page.getByLabel('Пароль от аккаунта').fill('right-password')
  await submit.click()
  const status = page.getByRole('status')
  await expect(status).toContainText('Аккаунт будет удалён')
  await expect(status).toContainText('войдите в аккаунт до этой даты')
  expect(sent.map((s) => s.operationName)).toEqual(['DELETE_ACCOUNT', 'DELETE_ACCOUNT'])
  expect(sent[1]?.variables).toEqual({ pass: 'right-password' })

  await page.getByRole('button', { name: 'Понятно' }).click()
  await expect(page).toHaveURL(/\/signin/)

  expect(errors).toEqual([])
})
