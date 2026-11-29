import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Страница «Сообщения» на подменённом GraphQL: список диалогов с поиском, открытый чат
 * с группировкой и датами, «в сети», ответ на сообщение, отправка и раскладка на телефоне.
 */

const ME = 2
const PEER = 10
const MIN = 60_000

const today = new Date()
today.setHours(12, 0, 0, 0)
const at = (offsetMin: number) => today.getTime() + offsetMin * MIN

const raw = (id: number, senderId: number, text: string, date: number, replyTo: number | null = null) => ({
  __typename: 'Message',
  id,
  text,
  date,
  senderId,
  recipientId: senderId === ME ? PEER : ME,
  editedAt: null,
  forwardedFrom: null,
  forwardedFromId: null,
  replyToId: replyTo ?? 0,
  replyTo: null,
  attachments: [],
  reactions: [],
})

interface State {
  messages: ReturnType<typeof raw>[]
  calls: { op: string; variables: Record<string, unknown> }[]
}

const initialState = (): State => ({
  messages: [
    // Вчера: отдельный день, значит отдельный разделитель
    raw(1, PEER, 'Вчерашнее сообщение', at(-24 * 60)),
    // Сегодня: три подряд от собеседника — одна группа
    raw(2, PEER, 'Привет!', at(0)),
    raw(3, PEER, 'Смотрел новую серию?', at(1)),
    raw(4, PEER, 'Концовка огонь', at(2)),
    // Мой ответ — новая группа
    raw(5, ME, 'Ещё нет, вечером', at(3)),
  ],
  calls: [],
})

const conversation = (id: number, login: string, last: ReturnType<typeof raw>, unread = 0) => ({
  __typename: 'Conversation',
  unread,
  muted: false,
  archived: false,
  pinned: false,
  user: { __typename: 'User', id, login, avatar: '' },
  lastMessage: last,
})

const mockGraphql = (s: State) => async (route: Route) => {
  const body = route.request().postDataJSON() as { operationName?: string; variables?: Record<string, unknown> }
  const op = body?.operationName ?? ''
  const variables = body?.variables ?? {}
  s.calls.push({ op, variables })
  let data: unknown = null
  switch (op) {
    case 'REFRESH':
      data = {
        refresh: {
          __typename: 'User',
          id: ME,
          login: 'Admin',
          avatar: '',
          email: 'admin@example.com',
          isActivated: true,
          isAdmin: false,
        },
      }
      break
    case 'CONVERSATIONS':
      data = {
        getConversations: [
          conversation(PEER, 'sakura', s.messages[s.messages.length - 1]),
          conversation(11, 'naruto', raw(100, 11, 'Даттебаё', at(-60)), 3),
        ],
      }
      break
    case 'MESSAGES':
      // Сервер отдаёт историю от новых к старым
      data = { getMessages: Number(variables.userId) === PEER && !variables.beforeId ? [...s.messages].reverse() : [] }
      break
    case 'PROFILE':
      data = {
        getUser: {
          __typename: 'User',
          id: PEER,
          login: 'sakura',
          avatar: '',
          status: null,
          city: null,
          work: null,
          education: null,
          about: null,
          website: null,
          birthDate: null,
          backgroundImage: null,
        },
        getFriendState: {
          __typename: 'FriendState',
          status: 'FRIEND',
          friendsCount: 0,
          subscribersCount: 0,
          subscriptionsCount: 0,
        },
        photosCount: 0,
        videosCount: 0,
      }
      break
    case 'PINNED_MESSAGES':
      data = { getPinnedMessages: [] }
      break
    case 'PEER_READ':
      data = { getPeerRead: 5 }
      break
    case 'PRESENCE':
      data = { getPresence: { __typename: 'Presence', online: true, lastSeenAt: null } }
      break
    case 'MARK_READ':
      data = { markRead: true }
      break
    case 'SEND_MESSAGE': {
      const replyId = Number(variables.replyTo ?? 0)
      const reply = s.messages.find((m) => m.id === replyId)
      const message = {
        ...raw(s.messages.length + 1000, ME, String(variables.text ?? ''), Date.now(), replyId || null),
        replyTo: reply
          ? {
              __typename: 'ReplyPreview',
              id: reply.id,
              senderId: reply.senderId,
              text: reply.text,
              attachmentKind: null,
              attachmentName: null,
            }
          : null,
      }
      s.messages.push(message)
      data = { sendMessage: message }
      break
    }
  }
  if (!data) {
    await route.continue()
    return
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

const open = async (page: Page, s: State, path = '/messages') => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('**/graphql', mockGraphql(s))
  await page.goto(path)
  await expect(page.getByTestId('dialog').first()).toBeVisible()
  return errors
}

const message = (page: Page, text: string) => page.getByTestId('message').filter({ hasText: text })

test('список диалогов: последнее сообщение, счётчик непрочитанных и поиск', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)

  await expect(page.getByText('Выберите диалог')).toBeVisible()
  const dialogs = page.getByTestId('dialog')
  await expect(dialogs).toHaveCount(2)
  await expect(dialogs.filter({ hasText: 'sakura' })).toContainText('Вы: Ещё нет, вечером')
  await expect(dialogs.filter({ hasText: 'naruto' })).toContainText('3')

  const search = page.getByRole('searchbox', { name: 'Поиск по диалогам' })
  await search.fill('нар')
  await expect(dialogs).toHaveCount(0)
  await search.fill('naru')
  await expect(dialogs).toHaveCount(1)
  await search.fill('огонь')
  await expect(dialogs).toHaveCount(0)
  await search.fill('вечером')
  await expect(dialogs).toHaveCount(1)
  await search.fill('zzz')
  await expect(page.getByText('Ничего не найдено')).toBeVisible()
  await search.fill('')
  await expect(dialogs).toHaveCount(2)

  await dialogs.filter({ hasText: 'sakura' }).click()
  await expect(page).toHaveURL(/\/messages\/10$/)
  await expect(message(page, 'Привет!')).toBeVisible()
  expect(errors).toEqual([])
})

test('чат: шапка «в сети», даты, группы подряд идущих и прочитанное', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s, '/messages/10')

  await expect(page.getByRole('link', { name: /sakura\s*в сети/ })).toBeVisible()
  await expect(page.getByRole('link', { name: /sakura\s*в сети/ }).getByTestId('online-dot')).toBeVisible()

  await expect(page.getByText('Вчера', { exact: true })).toBeVisible()
  await expect(page.getByText('Сегодня', { exact: true })).toBeVisible()

  await expect(message(page, 'Вчерашнее сообщение')).toHaveAttribute('data-group', 'single')
  await expect(message(page, 'Привет!')).toHaveAttribute('data-group', 'start')
  await expect(message(page, 'Смотрел новую серию?')).toHaveAttribute('data-group', 'middle')
  await expect(message(page, 'Концовка огонь')).toHaveAttribute('data-group', 'end')
  await expect(message(page, 'Ещё нет, вечером')).toHaveAttribute('data-group', 'single')

  // Аватар собеседника — только у последнего сообщения группы, у своих сообщений его нет
  await expect(message(page, 'Концовка огонь').getByText('S', { exact: true })).toBeVisible()
  await expect(message(page, 'Привет!').getByText('S', { exact: true })).toHaveCount(0)
  await expect(message(page, 'Ещё нет, вечером').getByTitle('Прочитано')).toBeVisible()
  expect(errors).toEqual([])
})

test('ответ на сообщение и отправка: кнопка микрофона сменяется кнопкой отправки', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s, '/messages/10')

  await message(page, 'Концовка огонь').locator('div').first().click({ button: 'right' })
  await page.getByText('Ответить', { exact: true }).click()
  await expect(page.getByText('Ответ: Концовка огонь')).toBeVisible()

  const input = page.getByPlaceholder('Написать сообщение…')
  await expect(page.getByRole('button', { name: 'Отправить' })).toHaveCount(0)
  await input.fill('Согласна!')
  await page.getByRole('button', { name: 'Отправить' }).click()

  const sent = message(page, 'Согласна!')
  await expect(sent).toBeVisible()
  await expect(sent).toContainText('Концовка огонь')
  await expect(input).toHaveValue('')
  expect(s.calls.find((c) => c.op === 'SEND_MESSAGE')?.variables).toMatchObject({
    to: 10,
    text: 'Согласна!',
    replyTo: 4,
  })
  expect(errors).toEqual([])
})

test('на телефоне виден либо список, либо чат, и кнопка «назад» возвращает к списку', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const s = initialState()
  const errors = await open(page, s)

  await expect(page.getByText('Выберите диалог')).toBeHidden()
  await page.getByTestId('dialog').filter({ hasText: 'sakura' }).click()
  await expect(message(page, 'Привет!')).toBeVisible()
  await expect(page.getByTestId('dialog').first()).toBeHidden()

  await page.getByRole('link', { name: 'К диалогам' }).click()
  await expect(page).toHaveURL(/\/messages$/)
  await expect(page.getByTestId('dialog').first()).toBeVisible()

  const width = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(width).toBeLessThanOrEqual(390)
  expect(errors).toEqual([])
})
