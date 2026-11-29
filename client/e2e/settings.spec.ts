import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Настройки проверяются на подменённых ответах GraphQL: тест не зависит от базы
 * и ничего не меняет у настоящих пользователей.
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

const profile = {
  data: {
    getUser: {
      __typename: 'User',
      id: 1,
      login: 'tester',
      avatar: '',
      status: '',
      city: 'Казань',
      work: '',
      education: '',
      about: '',
      website: '',
      birthDate: null,
      backgroundImage: '',
    },
    getFriendState: {
      __typename: 'FriendState',
      status: 'self',
      friendsCount: 0,
      subscribersCount: 0,
      subscriptionsCount: 0,
    },
    photosCount: 0,
    videosCount: 0,
  },
}

type Sent = { operationName?: string; variables?: Record<string, unknown> }

/** Подменяет нужные операции по имени и запоминает отправленные мутации. */
const mockGraphql = async (page: Page, sent: Sent[]) => {
  await page.route('**/graphql', async (route: Route) => {
    const raw = route.request().postData() ?? ''
    let body: Sent = {}
    try {
      body = JSON.parse(raw)
    } catch {
      // multipart (загрузка файла) — такие операции тест не трогает
    }
    const op = body.operationName
    let payload: unknown = null
    if (op === 'REFRESH') payload = { data: { refresh: me } }
    if (op === 'PROFILE') payload = profile
    if (op === 'UPDATE_PROFILE') {
      sent.push(body)
      const v = body.variables ?? {}
      payload = { data: { updateUser: { __typename: 'typeUpdateUser', ...v } } }
    }
    if (op === 'CHANGE_PASSWORD') {
      sent.push(body)
      payload = { data: { changePassword: true } }
    }
    if (!payload) {
      await route.continue()
      return
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
  })
}

test('настройки: разделы слева, строка профиля раскрывается и сохраняется', async ({ page }) => {
  const errors: string[] = []
  const sent: Sent[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await mockGraphql(page, sent)

  await page.goto('/settings')

  const menu = page.getByRole('navigation', { name: 'Разделы настроек' })
  await expect(menu.getByRole('button', { name: /Профиль/ })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', { name: 'Профиль' })).toBeVisible()
  // Строка «название — значение — Изменить»
  const cityRow = page.getByTestId('settings-row').filter({ hasText: 'Город' })
  await expect(cityRow).toContainText('Казань')

  await page.getByRole('button', { name: 'Изменить: Статус' }).click()
  await page.getByRole('textbox', { name: 'Статус' }).fill('Смотрю аниме')
  await page.getByRole('button', { name: 'Сохранить' }).click()

  const statusRow = page.getByTestId('settings-row').filter({ hasText: 'Статус' })
  await expect(statusRow).toContainText('Смотрю аниме')
  await expect(statusRow).toContainText('Сохранено')
  // Остальные поля уходят вместе с изменённым и не затираются
  expect(sent[0]?.variables).toMatchObject({ status: 'Смотрю аниме', city: 'Казань', login: 'tester' })

  // Безопасность: смена пароля
  await menu.getByRole('button', { name: /Безопасность/ }).click()
  await expect(page).toHaveURL(/section=security/)
  await page.getByRole('button', { name: 'Изменить: Пароль' }).click()
  await page.getByLabel('Текущий пароль').fill('old-password-1')
  await page.getByLabel('Новый пароль', { exact: true }).fill('Tsundere-Nebula-2049!')
  await page.getByLabel('Повторите новый пароль').fill('Tsundere-Nebula-2049!')
  await page.getByRole('button', { name: 'Сменить пароль' }).click()
  await expect(page.getByText('Пароль изменён. Остальные сессии завершены.')).toBeVisible()
  expect(sent[1]?.operationName).toBe('CHANGE_PASSWORD')

  await expect(page.getByRole('link', { name: 'Выйти' })).toHaveAttribute('href', '/signout')

  // Аккаунт: почта и её статус
  await menu.getByRole('button', { name: /Аккаунт/ }).click()
  await expect(page.getByText('tester@example.com').last()).toBeVisible()
  await expect(page.getByText('Подтверждена')).toBeVisible()

  expect(errors).toEqual([])
})

test('настройки на телефоне: список разделов, раздел и «Назад»', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.setViewportSize({ width: 375, height: 812 })
  await mockGraphql(page, [])

  await page.goto('/settings')

  const menu = page.getByRole('navigation', { name: 'Разделы настроек' })
  await expect(menu).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Профиль' })).toBeHidden()

  await menu.getByRole('button', { name: /Фото и обложка/ }).click()
  await expect(menu).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Фото и обложка' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Изменить: Фотография профиля' })).toBeVisible()

  await page.getByRole('button', { name: /Назад/ }).click()
  await expect(menu).toBeVisible()
  await expect(page).not.toHaveURL(/section=/)

  expect(errors).toEqual([])
})
