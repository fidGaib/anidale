import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Упоминания @логин и хэштеги #тег на подменённом GraphQL: ссылки в тексте записи и комментария,
 * лента по тегу, подсказка людей при наборе @ в комментарии, экранирование разметки.
 */

const NOW = Date.now()
const owner = (id: number, login: string) => ({ __typename: 'Owner', id, login, avatar: '' })
const mention = (login: string, id: number) => ({ __typename: 'Mention', login, user: { __typename: 'Owner', id } })

const SAKURA = owner(10, 'Sakura')
const NARUTO = owner(11, 'naruto')
// С аватаркой: картинка в подсказке не должна растягиваться на весь список
const NAMI = { ...owner(12, 'nami'), avatar: 'avatars/na/nami.webp' }

const post = (id: number, text: string, mentions: ReturnType<typeof mention>[]) => ({
  __typename: 'Post',
  id,
  description: text,
  mentions,
  date: NOW - id * 60_000,
  images: [],
  videos: [],
  user: SAKURA,
  likesCount: 0,
  liked: false,
  commentsCount: 0,
  editedAt: null,
  pinned: false,
  archived: false,
  views: 1,
  repostsCount: 0,
  bookmarked: false,
  repostDeleted: false,
  article: null,
  community: null,
  music: [],
  repostOf: null,
})

interface Comment {
  __typename: 'Comment'
  id: number
  text: string
  date: number
  postId: number
  user: ReturnType<typeof owner>
  mentions: ReturnType<typeof mention>[]
}

interface State {
  posts: Record<string, ReturnType<typeof post>[]>
  comments: Comment[]
  calls: { op: string; variables: Record<string, unknown> }[]
}

const initialState = (): State => ({
  posts: {
    аниме: [
      post(101, 'Смотрим #Аниме с @naruto и @ghost, подробности на https://example.com/#anchor', [
        mention('naruto', 11),
      ]),
      post(102, '<img src=x onerror="window.__xss=1"> #аниме <b>не жирный</b>', []),
    ],
    фрирен: [post(103, 'Только #фрирен', [])],
  },
  comments: [],
  calls: [],
})

const mockGraphql = (s: State) => async (route: Route) => {
  const body = route.request().postDataJSON() as { operationName?: string; variables?: Record<string, unknown> }
  const op = body?.operationName ?? ''
  const variables = body?.variables ?? {}
  s.calls.push({ op, variables })
  let data: unknown = {}
  switch (op) {
    case 'REFRESH':
      data = {
        refresh: {
          __typename: 'RefreshUser',
          id: 2,
          login: 'me',
          avatar: '',
          email: 'me@example.com',
          isActivated: true,
          isAdmin: false,
        },
      }
      break
    case 'POSTS_BY_TAG': {
      const list = s.posts[String(variables.tag)] ?? []
      const limit = Number(variables.limit)
      const page = Number(variables.page)
      data = { getPostsByTag: list.slice(page * limit, page * limit + limit) }
      break
    }
    case 'GET_POST':
      data = {
        getPost:
          Object.values(s.posts)
            .flat()
            .find((p) => p.id === Number(variables.id)) ?? null,
      }
      break
    case 'COMMENTS':
      data = { getComments: s.comments.filter((c) => c.postId === Number(variables.postId)) }
      break
    case 'MENTION_SUGGESTIONS': {
      // Друзья первыми — порядок задаёт сервер
      const people = [NAMI, NARUTO, SAKURA]
      const q = String(variables.search).toLowerCase()
      data = { mentionSuggestions: people.filter((p) => p.login.toLowerCase().startsWith(q)) }
      break
    }
    case 'ADD_COMMENT': {
      const text = String(variables.text)
      const comment: Comment = {
        __typename: 'Comment',
        id: 500 + s.comments.length,
        text,
        date: NOW,
        postId: Number(variables.postId),
        user: owner(2, 'me'),
        mentions: text.includes('@nami') ? [mention('nami', 12)] : [],
      }
      s.comments.unshift(comment)
      data = { addComment: comment }
      break
    }
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

const open = async (page: Page, s: State, path: string) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('**/graphql', mockGraphql(s))
  await page.route('**/storage/**', (route) => route.fulfill({ status: 404, body: '' }))
  // Аватарка nami — большая картинка: в подсказке она должна ужаться до кружка
  await page.route('**/nami.webp*', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'image/svg+xml',
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="600" height="600"><rect width="600" height="600" fill="#c33"/></svg>',
    }),
  )
  await page.goto(path)
  return errors
}

test('лента по тегу: упоминания и теги — ссылки, остальное как было', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s, `/tag/${encodeURIComponent('Аниме')}`)

  await expect(page.getByRole('heading', { name: '#аниме' })).toBeVisible()
  // Тег приходит на сервер в нижнем регистре
  await expect.poll(() => s.calls.find((c) => c.op === 'POSTS_BY_TAG')?.variables.tag).toBe('аниме')

  const first = page.locator('[data-mention="naruto"]').first()
  await expect(first).toHaveAttribute('href', '/profile/11')
  await expect(first).toHaveText('@naruto')
  // Человека, которого сервер не признал, ссылкой не делаем
  await expect(page.getByText(/@ghost/)).toBeVisible()
  await expect(page.locator('a', { hasText: '@ghost' })).toHaveCount(0)
  // Обычная ссылка не сломалась, # внутри адреса — часть адреса
  const link = page.getByRole('link', { name: 'https://example.com/#anchor' })
  await expect(link).toHaveAttribute('href', 'https://example.com/#anchor')
  await expect(link).toHaveAttribute('rel', 'noopener noreferrer nofollow')
  await expect(page.locator('[data-hashtag="anchor"]')).toHaveCount(0)

  // Разметка в тексте — просто текст
  await expect(page.getByText('<img src=x onerror="window.__xss=1">', { exact: false })).toBeVisible()
  await expect(page.getByText('<b>не жирный</b>', { exact: false })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined()

  // Переход по тегу без перезагрузки страницы
  await page.goto(`/tag/${encodeURIComponent('фрирен')}`)
  await expect(page.getByRole('heading', { name: '#фрирен' })).toBeVisible()
  await expect(page.getByText('Только')).toBeVisible()
  await page.locator('[data-hashtag="фрирен"]').click()
  await expect(page).toHaveURL(new RegExp(`/tag/${encodeURIComponent('фрирен')}$`))

  await page.goto(`/tag/${encodeURIComponent('аниме')}`)
  await page.locator('[data-hashtag="аниме"]').first().click()
  await expect(page.getByRole('heading', { name: '#аниме' })).toBeVisible()
  expect(errors).toEqual([])
})

test('лента по тегу без записей и не тег', async ({ page }) => {
  const s = initialState()
  await open(page, s, `/tag/${encodeURIComponent('пусто')}`)
  await expect(page.getByText('Записей с этим тегом пока нет')).toBeVisible()
  await page.goto(`/tag/${encodeURIComponent('два слова')}`)
  await expect(page.getByText('Это не хэштег')).toBeVisible()
})

test('комментарий: подсказка после @, Enter выбирает человека, упоминание — ссылка', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s, `/tag/${encodeURIComponent('аниме')}?post=101`)

  const field = page.getByPlaceholder('Написать комментарий…')
  await expect(field).toBeVisible()
  await field.click()
  await field.pressSequentially('Привет, @na')

  const list = page.getByRole('listbox', { name: 'Упомянуть' })
  // Порядок — как отдал сервер (друзья первыми); буква-аватар скрыта от чтения, имя — логин
  await expect(list.getByRole('option')).toHaveCount(2)
  await expect(list.getByRole('option').nth(0)).toHaveAccessibleName('nami')
  await expect(list.getByRole('option').nth(1)).toHaveAccessibleName('naruto')
  // Список целиком на экране, а не обрезан краем окна с полем; аватарки — маленькие кружки
  const box = await list.boundingBox()
  const viewport = page.viewportSize()
  expect(box && viewport && box.y >= 0 && box.y + box.height <= viewport.height).toBe(true)
  // И не спрятан под окном записи: в середине списка — сам список, а не окно поверх него
  const onTop = await list.evaluate((el) => {
    const r = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2))
  })
  expect(onTop).toBe(true)
  for (const option of await list.getByRole('option').all()) {
    for (const img of await option.locator('img').all()) {
      const size = await img.boundingBox()
      expect(size && size.width <= 32 && size.height <= 32).toBe(true)
    }
  }
  await expect(list.getByRole('option', { name: 'nami' })).toHaveAttribute('aria-selected', 'true')
  await field.press('ArrowDown')
  await expect(list.getByRole('option', { name: 'naruto' })).toHaveAttribute('aria-selected', 'true')
  await field.press('ArrowUp')
  // Enter подставляет логин, а не отправляет комментарий
  await field.press('Enter')
  await expect(field).toHaveValue('Привет, @nami ')
  await expect(list).toHaveCount(0)
  expect(s.calls.some((c) => c.op === 'ADD_COMMENT')).toBe(false)

  // Escape закрывает подсказку
  await field.pressSequentially('и @s')
  await expect(page.getByRole('listbox', { name: 'Упомянуть' }).getByRole('option', { name: 'Sakura' })).toBeVisible()
  await field.press('Escape')
  await expect(page.getByRole('listbox', { name: 'Упомянуть' })).toHaveCount(0)
  await field.press('Backspace')
  await field.press('Backspace')
  await field.press('Enter')

  await expect.poll(() => s.calls.find((c) => c.op === 'ADD_COMMENT')?.variables.text).toBe('Привет, @nami и')
  const sent = page.locator('[data-mention="nami"]')
  await expect(sent).toHaveAttribute('href', '/profile/12')
  await expect(field).toHaveValue('')
  expect(errors).toEqual([])
})
