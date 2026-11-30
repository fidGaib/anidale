import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Список сообществ на подменённом GraphQL: вкладки со счётчиками, поиск, подписка,
 * выход через меню «…», заявка в закрытое сообщество и окно создания.
 */
const ME = 77

interface Community {
  id: number
  name: string
  description: string
  status: string
  isClosed: boolean
  isMember: boolean
  isAdmin: boolean
  isOwner: boolean
  membersCount: number
  hasRequested: boolean
}

const seed = (): Community[] => [
  {
    id: 1,
    name: 'Сёнэн-марафон',
    description: '',
    status: 'Онгоинги и обсуждения',
    isClosed: false,
    isMember: true,
    isAdmin: false,
    isOwner: false,
    membersCount: 1240,
    hasRequested: false,
  },
  {
    id: 2,
    name: 'Рисуем аниме-арты',
    description: 'Арты и туториалы',
    status: '',
    isClosed: false,
    isMember: true,
    isAdmin: true,
    isOwner: true,
    membersCount: 86,
    hasRequested: false,
  },
  {
    id: 3,
    name: 'Закрытый клуб косплея',
    description: '',
    status: 'Косплей · фотосеты',
    isClosed: true,
    isMember: false,
    isAdmin: false,
    isOwner: false,
    membersCount: 312,
    hasRequested: false,
  },
  {
    id: 4,
    name: 'Ночные просмотры',
    description: '',
    status: '',
    isClosed: false,
    isMember: false,
    isAdmin: false,
    isOwner: false,
    membersCount: 2310,
    hasRequested: false,
  },
]

const card = (c: Community) => ({
  __typename: 'Community',
  id: c.id,
  name: c.name,
  description: c.description,
  status: c.status,
  avatar: '',
  membersCount: c.membersCount,
  isClosed: c.isClosed,
  isMember: c.isMember,
  isAdmin: c.isAdmin,
  isOwner: c.isOwner,
})

const membership = (c: Community) => ({
  __typename: 'Community',
  id: c.id,
  membersCount: c.membersCount,
  isMember: c.isMember,
  isAdmin: c.isAdmin,
  canView: !c.isClosed || c.isMember,
  hasRequested: c.hasRequested,
  isBanned: false,
})

const mockCommunities = async (page: Page) => {
  const all = seed()
  await page.route('**/graphql', async (route: Route) => {
    const request = route.request().postDataJSON() as { operationName?: string; variables?: Record<string, unknown> }
    const vars = request?.variables ?? {}
    const find = () => all.find((c) => c.id === vars.id)!
    let payload: unknown = null
    switch (request?.operationName) {
      case 'REFRESH':
        payload = {
          data: {
            refresh: {
              __typename: 'RefreshUser',
              id: ME,
              login: 'tester',
              avatar: '',
              email: 't@example.test',
              isActivated: true,
              isAdmin: false,
            },
          },
        }
        break
      case 'COMMUNITIES': {
        const search = String(vars.search ?? '').toLowerCase()
        const list = all
          .filter((c) => (vars.filter === 'mine' ? c.isMember : vars.filter === 'managed' ? c.isAdmin : true))
          .filter((c) => !search || c.name.toLowerCase().includes(search))
          .slice(Number(vars.offset ?? 0), Number(vars.offset ?? 0) + Number(vars.limit ?? 30))
        payload = { data: { getCommunities: list.map(card) } }
        break
      }
      case 'USER_COMMUNITIES':
        payload = {
          data: {
            getUserCommunities: {
              __typename: 'UserCommunities',
              total: all.filter((c) => c.isMember).length,
              items: [],
            },
          },
        }
        break
      case 'JOIN_COMMUNITY': {
        const c = find()
        if (c.isClosed) c.hasRequested = true
        else {
          c.isMember = true
          c.membersCount++
        }
        payload = { data: { joinCommunity: membership(c) } }
        break
      }
      case 'LEAVE_COMMUNITY': {
        const c = find()
        c.isMember = false
        c.membersCount--
        payload = { data: { leaveCommunity: membership(c) } }
        break
      }
    }
    if (!payload) return route.continue()
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
  })
}

const cardOf = (page: Page, name: string) => page.getByTestId('community-card').filter({ hasText: name })

test.beforeEach(async ({ page }) => {
  await mockCommunities(page)
})

test('мои сообщества: счётчики вкладок, роли и подписка', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/communities')

  await expect(page.getByRole('heading', { name: /Сообщества/ })).toBeVisible()
  await expect(page.getByRole('tab', { name: 'Мои сообщества 2' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('tab', { name: 'Управление 1' })).toBeVisible()
  await expect(page.getByTestId('community-card')).toHaveCount(2)

  const marathon = cardOf(page, 'Сёнэн-марафон')
  await expect(marathon).toContainText('Онгоинги и обсуждения')
  await expect(marathon).toContainText('1240 участников')
  await expect(marathon.getByRole('button', { name: 'Вы подписаны' })).toBeVisible()
  await expect(cardOf(page, 'Рисуем аниме-арты')).toContainText('Вы создатель')

  await page.getByRole('tab', { name: /Управление/ }).click()
  await expect(page.getByTestId('community-card')).toHaveCount(1)
  await expect(cardOf(page, 'Рисуем аниме-арты')).toBeVisible()
  expect(errors).toEqual([])
})

test('отписка через меню «…» убирает сообщество из моих', async ({ page }) => {
  await page.goto('/communities')
  const marathon = cardOf(page, 'Сёнэн-марафон')
  await marathon.getByRole('button', { name: 'Ещё' }).click()
  // Создателю пункт «Отписаться» не показываем, подписчику — да
  await page.getByText('Отписаться', { exact: true }).click()

  await expect(marathon).toHaveCount(0)
  await expect(page.getByRole('tab', { name: 'Мои сообщества 1' })).toBeVisible()

  await cardOf(page, 'Рисуем аниме-арты').getByRole('button', { name: 'Ещё' }).click()
  await expect(page.getByText('Открыть сообщество')).toBeVisible()
  await expect(page.getByText('Отписаться', { exact: true })).toHaveCount(0)
})

test('поиск: подписка на открытое и заявка в закрытое сообщество', async ({ page }) => {
  await page.goto('/communities')
  await page.getByRole('tab', { name: /Поиск/ }).click()
  await expect(page.getByTestId('community-card')).toHaveCount(4)

  const night = cardOf(page, 'Ночные просмотры')
  await night.getByRole('button', { name: 'Подписаться' }).click()
  await expect(night.getByRole('button', { name: 'Вы подписаны' })).toBeVisible()
  await expect(night).toContainText('2311 участников')

  const cosplay = cardOf(page, 'Закрытый клуб косплея')
  await expect(cosplay).toContainText('Закрытое')
  await cosplay.getByRole('button', { name: 'Подать заявку' }).click()
  await expect(cosplay.getByRole('button', { name: 'Заявка отправлена' })).toBeDisabled()

  // Поиск из любой вкладки ищет по всем сообществам
  await page.getByRole('tab', { name: /Мои сообщества/ }).click()
  await page.getByRole('searchbox', { name: 'Поиск сообществ' }).fill('клуб')
  await expect(page.getByRole('tab', { name: /Поиск/ })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByTestId('community-card')).toHaveCount(1)
  await expect(page.getByText('Найдено: 1')).toBeVisible()

  await page.getByRole('searchbox', { name: 'Поиск сообществ' }).fill('такого нет')
  await expect(page.getByText('По вашему запросу ничего не нашлось')).toBeVisible()
})

test('название ведёт в сообщество, кнопка открывает окно создания', async ({ page }) => {
  await page.goto('/communities')
  await page.getByRole('button', { name: 'Создать сообщество' }).click()
  await expect(page.getByText('Новое сообщество')).toBeVisible()
  await page.keyboard.press('Escape')

  await expect(cardOf(page, 'Сёнэн-марафон').getByRole('link', { name: 'Сёнэн-марафон' })).toHaveAttribute(
    'href',
    '/community/1',
  )
})

test('на телефоне вкладки и карточки умещаются в ширину экрана', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto('/communities')
  await expect(page.getByTestId('community-card')).toHaveCount(2)
  const width = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(width).toBeLessThanOrEqual(375)
  await expect(page.getByRole('button', { name: 'Создать сообщество' })).toBeVisible()
})
