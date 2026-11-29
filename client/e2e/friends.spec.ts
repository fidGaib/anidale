import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/** Страница «Друзья» на подменённом GraphQL: раскладка, поиск, переходы и кнопки дружбы. */

const ME = { __typename: 'User', id: 2, login: 'Admin', avatar: '', status: null, city: null }
const user = (id: number, login: string, status: string | null = null, city: string | null = null) => ({
  __typename: 'User',
  id,
  login,
  avatar: '',
  status,
  city,
})

interface State {
  friends: ReturnType<typeof user>[]
  subscribers: ReturnType<typeof user>[]
  subscriptions: ReturnType<typeof user>[]
  people: ReturnType<typeof user>[]
  online: number[]
  calls: { op: string; variables: Record<string, unknown> }[]
}

const initialState = (): State => ({
  friends: [user(10, 'sakura', 'Смотрю Фрирен'), user(11, 'naruto', null, 'Коноха')],
  subscribers: [user(20, 'hinata')],
  subscriptions: [],
  people: [ME, user(10, 'sakura', 'Смотрю Фрирен'), user(20, 'hinata'), user(30, 'kakashi')],
  online: [10],
  calls: [],
})

const state = (s: State) => ({
  __typename: 'FriendState',
  friendsCount: s.friends.length,
  subscribersCount: s.subscribers.length,
  subscriptionsCount: s.subscriptions.length,
})

const ids = (list: { id: number }[]) => list.map((u) => ({ __typename: 'User', id: u.id }))

const mockGraphql = (s: State) => async (route: Route) => {
  const body = route.request().postDataJSON() as { operationName?: string; variables?: Record<string, unknown> }
  const op = body?.operationName ?? ''
  const variables = body?.variables ?? {}
  s.calls.push({ op, variables })
  const userId = Number(variables.userId)
  let data: unknown = null
  switch (op) {
    case 'REFRESH':
      data = { refresh: { __typename: 'User', id: 2, login: 'Admin', avatar: '', email: 'admin@example.com', isActivated: true, isAdmin: true } }
      break
    case 'FRIENDS_OVERVIEW':
      data = {
        getFriendState: state(s),
        friends: ids(s.friends),
        subscriptions: ids(s.subscriptions),
        subscribers: ids(s.subscribers),
        online: s.online.map((id) => ({ __typename: 'User', id })),
      }
      break
    case 'FRIENDS_PAGE':
      data = { getFriends: s.friends }
      break
    case 'SUBSCRIBERS_PAGE':
      data = { getSubscribers: s.subscribers }
      break
    case 'SUBSCRIPTIONS_PAGE':
      data = { getSubscriptions: s.subscriptions }
      break
    case 'PEOPLE_PAGE': {
      const q = String(variables.search ?? '').toLowerCase()
      data = { getUsers: s.people.filter((u) => u.login.includes(q)) }
      break
    }
    case 'SUBSCRIBE': {
      const target = s.people.find((u) => u.id === userId) ?? user(userId, `user${userId}`)
      const wasSubscriber = s.subscribers.some((u) => u.id === userId)
      s.subscribers = s.subscribers.filter((u) => u.id !== userId)
      if (wasSubscriber) s.friends.push(target)
      else s.subscriptions.push(target)
      data = { subscribe: { ...state(s), status: wasSubscriber ? 'FRIEND' : 'SUBSCRIBED' } }
      break
    }
    case 'UNSUBSCRIBE': {
      const wasFriend = s.friends.find((u) => u.id === userId)
      s.friends = s.friends.filter((u) => u.id !== userId)
      s.subscriptions = s.subscriptions.filter((u) => u.id !== userId)
      if (wasFriend) s.subscribers.push(wasFriend)
      data = { unsubscribe: { ...state(s), status: wasFriend ? 'SUBSCRIBER' : 'NONE' } }
      break
    }
  }
  if (!data) {
    await route.continue()
    return
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

const open = async (page: Page, s: State) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('**/graphql', mockGraphql(s))
  await page.goto('/friends')
  await expect(page.getByTestId('friend-card').first()).toBeVisible()
  return errors
}

const card = (page: Page, login: string) => page.getByTestId('friend-card').filter({ hasText: login })

test('друзья: карточки, счётчики, «в сети» и переходы', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)

  const nav = page.getByRole('navigation', { name: 'Разделы друзей' })
  await expect(nav.getByRole('button', { name: /Мои друзья\s*2/ })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Подписчики\s*1/ })).toBeVisible()
  await expect(page.getByRole('tab', { name: /Все друзья\s*2/ })).toBeVisible()
  await expect(page.getByRole('tab', { name: /Друзья в сети\s*1/ })).toBeVisible()

  const sakura = card(page, 'sakura')
  await expect(sakura.getByTestId('online-dot')).toBeVisible()
  await expect(sakura).toContainText('в сети')
  await expect(sakura).toContainText('Смотрю Фрирен')
  await expect(card(page, 'naruto')).toContainText('Коноха')
  await expect(card(page, 'naruto').getByTestId('online-dot')).toHaveCount(0)
  await expect(sakura.getByRole('link', { name: 'Написать сообщение' })).toHaveAttribute('href', '/messages/10')
  await expect(sakura.getByRole('link', { name: 'sakura', exact: true })).toHaveAttribute('href', '/profile/10')

  // «Друзья в сети» оставляет только тех, кто онлайн
  await page.getByRole('tab', { name: /Друзья в сети/ }).click()
  await expect(page.getByTestId('friend-card')).toHaveCount(1)
  await page.getByRole('tab', { name: /Все друзья/ }).click()
  await expect(page.getByTestId('friend-card')).toHaveCount(2)

  await sakura.getByRole('link', { name: 'Написать сообщение' }).click()
  await expect(page).toHaveURL(/\/messages\/10$/)
  expect(errors).toEqual([])
})

test('друзья: удаление через меню «…»', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)

  await card(page, 'naruto').getByRole('button', { name: 'Действия с naruto' }).click()
  await page.getByRole('menuitem', { name: 'Удалить из друзей' }).click()

  await expect(card(page, 'naruto')).toHaveCount(0)
  expect(s.calls.find((c) => c.op === 'UNSUBSCRIBE')?.variables).toEqual({ userId: 11 })
  await expect(
    page.getByRole('navigation', { name: 'Разделы друзей' }).getByRole('button', { name: /Мои друзья\s*1/ }),
  ).toBeVisible()
  expect(errors).toEqual([])
})

test('поиск: фильтр по друзьям и переход к поиску среди всех', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)

  await page.getByPlaceholder('Поиск друзей').fill('nar')
  await expect(page.getByTestId('friend-card')).toHaveCount(1)
  await expect(card(page, 'naruto')).toBeVisible()

  await page.getByPlaceholder('Поиск друзей').fill('kak')
  await expect(page.getByText('Здесь никого с таким логином')).toBeVisible()
  await page.getByRole('button', { name: 'Искать «kak» среди всех людей' }).click()

  await expect(card(page, 'kakashi')).toBeVisible()
  await expect(page.getByTestId('friend-card')).toHaveCount(1)
  expect(s.calls.some((c) => c.op === 'PEOPLE_PAGE' && c.variables.search === 'kak')).toBe(true)
  expect(errors).toEqual([])
})

test('все люди и подписчики: добавить в друзья и отменить заявку', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const nav = page.getByRole('navigation', { name: 'Разделы друзей' })

  await nav.getByRole('button', { name: /Все люди/ }).click()
  await expect(card(page, 'Admin')).toContainText('Это вы')
  await expect(card(page, 'Admin').getByRole('button')).toHaveCount(0)
  await expect(card(page, 'sakura').getByRole('button', { name: 'Действия с sakura' })).toBeVisible()

  const kakashi = card(page, 'kakashi')
  await kakashi.getByRole('button', { name: 'Добавить в друзья' }).click()
  await expect(kakashi.getByRole('button', { name: 'Отменить заявку' })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Исходящие заявки\s*1/ })).toBeVisible()

  await kakashi.getByRole('button', { name: 'Отменить заявку' }).click()
  await expect(kakashi.getByRole('button', { name: 'Добавить в друзья' })).toBeVisible()
  expect(s.calls.filter((c) => c.op === 'SUBSCRIBE' || c.op === 'UNSUBSCRIBE').map((c) => c.op)).toEqual([
    'SUBSCRIBE',
    'UNSUBSCRIBE',
  ])

  // Подписчик после «Добавить в друзья» становится другом и уходит из списка заявок
  await nav.getByRole('button', { name: /Подписчики/ }).click()
  await card(page, 'hinata').getByRole('button', { name: 'Добавить в друзья' }).click()
  await expect(page.getByText('Подписчиков пока нет')).toBeVisible()
  await expect(nav.getByRole('button', { name: /Мои друзья\s*3/ })).toBeVisible()
  expect(errors).toEqual([])
})

test('на телефоне разделы над списком и без горизонтальной прокрутки', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const s = initialState()
  const errors = await open(page, s)

  const navBox = await page.getByRole('navigation', { name: 'Разделы друзей' }).boundingBox()
  const listBox = await page.getByTestId('friend-card').first().boundingBox()
  expect(navBox && listBox && navBox.y < listBox.y).toBe(true)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(overflow).toBeLessThanOrEqual(0)
  expect(errors).toEqual([])
})
