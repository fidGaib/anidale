import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Страница «Закладки» на подменённом GraphQL: фильтры по типам, поиск, «Убрать из закладок»,
 * пустые состояния и мобильная ширина. Картинки хранилища подменяются цветными SVG.
 */

const HOUR = 3_600_000
const NOW = Date.now()

const owner = (id: number, login: string) => ({ __typename: 'Owner', id, login, avatar: '' })

const image = (id: number, postId: number) => ({
  __typename: 'PostImages',
  id,
  high: `e2e/img${id}`,
  small: `e2e/img${id}`,
  medium: `e2e/img${id}`,
  original: '',
  originalSize: 0,
  width: 0,
  height: 0,
  saved: false,
  type: 'POST',
  postId,
})

interface PostInput {
  id: number
  text: string
  user: ReturnType<typeof owner>
  hoursAgo: number
  images?: ReturnType<typeof image>[]
  article?: { id: number; title: string; excerpt: string }
  community?: { id: number; name: string }
}

const post = ({ id, text, user, hoursAgo, images = [], article, community }: PostInput) => ({
  __typename: 'Post',
  id,
  description: text,
  date: NOW - hoursAgo * HOUR,
  images,
  videos: [],
  user,
  likesCount: 3,
  liked: false,
  commentsCount: 1,
  editedAt: null,
  pinned: false,
  archived: false,
  views: 10,
  repostsCount: 0,
  bookmarked: true,
  repostDeleted: false,
  article: article ? { __typename: 'ArticleCard', cover: '', ...article } : null,
  community: community ? { __typename: 'CommunityBrief', avatar: '', ...community } : null,
  music: [],
  repostOf: null,
  mentions: [],
  poll: null,
})

const photo = (id: number, ownerId: number, postId: number | null, hoursAgo: number) => ({
  __typename: 'Photo',
  id,
  source: postId ? 'POST' : 'ALBUM',
  postId,
  ownerId,
  high: `e2e/photo${id}`,
  medium: `e2e/photo${id}`,
  small: `e2e/photo${id}`,
  vertical: false,
  type: 'POST',
  date: NOW - (hoursAgo + 24) * HOUR,
  saved: true,
  savedAt: NOW - hoursAgo * HOUR,
})

const video = (id: number, title: string, user: ReturnType<typeof owner>, hoursAgo: number) => ({
  __typename: 'Video',
  id,
  title,
  file: `e2e/video${id}.mp4`,
  fileAv1: '',
  hls: '',
  size: 1000,
  type: 'video/mp4',
  date: NOW - (hoursAgo + 24) * HOUR,
  postId: null,
  saved: true,
  savedAt: NOW - hoursAgo * HOUR,
  user,
})

const SAKURA = owner(10, 'sakura')
const NARUTO = owner(11, 'naruto')

interface State {
  posts: ReturnType<typeof post>[]
  photos: ReturnType<typeof photo>[]
  videos: ReturnType<typeof video>[]
  calls: { op: string; variables: Record<string, unknown> }[]
}

const fullState = (): State => ({
  posts: [
    post({
      id: 101,
      text: 'Пересматриваю «Фрирен» — лучший тайтл сезона',
      user: SAKURA,
      hoursAgo: 2,
      images: [image(1, 101)],
    }),
    post({
      id: 102,
      text: 'Подборка опенингов 2024 года',
      user: NARUTO,
      hoursAgo: 30,
      community: { id: 5, name: 'Аниме-музыка' },
    }),
    post({
      id: 103,
      text: '',
      user: SAKURA,
      hoursAgo: 50,
      article: { id: 7, title: 'Как устроен мир «Ван-Пис»', excerpt: 'Разбираем карту Гранд Лайн' },
    }),
  ],
  photos: [photo(201, 10, 101, 1), photo(202, 11, null, 5), photo(203, 10, null, 9)],
  videos: [video(301, 'AMV по Наруто', NARUTO, 3), video(302, 'Обзор сезона', SAKURA, 40)],
  calls: [],
})

const emptyState = (): State => ({ posts: [], photos: [], videos: [], calls: [] })

const mockGraphql = (s: State) => async (route: Route) => {
  const body = route.request().postDataJSON() as { operationName?: string; variables?: Record<string, unknown> }
  const op = body?.operationName ?? ''
  const variables = body?.variables ?? {}
  s.calls.push({ op, variables })
  const id = Number(variables.id)
  let data: unknown = null
  switch (op) {
    case 'REFRESH':
      data = {
        refresh: {
          __typename: 'User',
          id: 2,
          login: 'Admin',
          avatar: '',
          email: 'admin@example.com',
          isActivated: true,
          isAdmin: true,
        },
      }
      break
    case 'BOOKMARKS': {
      const limit = Number(variables.limit)
      const page = Number(variables.page)
      data = { getBookmarks: s.posts.slice(page * limit, page * limit + limit) }
      break
    }
    case 'GET_SAVED_PHOTOS': {
      const offset = Number(variables.offset ?? 0)
      data = { getSavedPhotos: s.photos.slice(offset, offset + Number(variables.limit ?? 24)) }
      break
    }
    case 'GET_SAVED_VIDEOS': {
      const offset = Number(variables.offset ?? 0)
      data = { getSavedVideos: s.videos.slice(offset, offset + Number(variables.limit ?? 24)) }
      break
    }
    case 'BOOKMARK_POST':
      if (!variables.bookmarked) s.posts = s.posts.filter((p) => p.id !== id)
      data = { bookmarkPost: true }
      break
    case 'SAVE_PHOTO':
      if (!variables.saved) s.photos = s.photos.filter((p) => p.id !== id)
      data = { savePhoto: true }
      break
    case 'SAVE_VIDEO':
      if (!variables.saved) s.videos = s.videos.filter((v) => v.id !== id)
      data = { saveVideo: true }
      break
  }
  if (!data) {
    await route.continue()
    return
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

/** Цветная заглушка вместо файла из хранилища: у каждой картинки свой оттенок. */
const fakeImage = async (route: Route) => {
  const url = route.request().url()
  if (!/\.(webp|avif|png|jpe?g)(\?|$)/.test(url)) {
    await route.fulfill({ status: 404, body: '' })
    return
  }
  const hue = [...url].reduce((sum, ch) => sum + ch.charCodeAt(0), 0) % 360
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="480"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(${hue},55%,45%)"/><stop offset="1" stop-color="hsl(${
    (hue + 60) % 360
  },60%,22%)"/></linearGradient></defs><rect width="640" height="480" fill="url(#g)"/><circle cx="470" cy="150" r="70" fill="hsla(${
    (hue + 180) % 360
  },70%,70%,.35)"/></svg>`
  await route.fulfill({ status: 200, contentType: 'image/svg+xml', body: svg })
}

const open = async (page: Page, s: State, path = '/bookmarks') => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  // Ошибки в консоли тоже считаются; недогруженные файлы (аватар, превью видео) — нет
  page.on('console', (message) => {
    if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) errors.push(message.text())
  })
  await page.route('**/graphql', mockGraphql(s))
  await page.route('**/storage/**', fakeImage)
  await page.goto(path)
  await expect(page.getByRole('heading', { name: 'Закладки' })).toBeVisible()
  return errors
}

const filters = (page: Page) => page.getByRole('navigation', { name: 'Типы закладок' })
const cards = (page: Page) => page.getByTestId('bookmark-card')

test('закладки: фильтры по типам со счётчиками, карточки с автором и датой', async ({ page }) => {
  const s = fullState()
  const errors = await open(page, s)

  const nav = filters(page)
  await expect(nav.getByRole('button', { name: /Все\s*8/ })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Записи\s*2/ })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Статьи\s*1/ })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Фото\s*3/ })).toBeVisible()
  await expect(nav.getByRole('button', { name: /Видео\s*2/ })).toBeVisible()
  // Музыка у нас не сохраняется в закладки — такого фильтра нет
  await expect(nav.getByRole('button', { name: /Музыка/ })).toHaveCount(0)

  // «Все»: разделы с превью каждого типа
  await expect(page.getByRole('region', { name: 'Записи' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Фото' }).getByTestId('bookmark-photo')).toHaveCount(3)
  await expect(page.getByRole('region', { name: 'Видео' }).getByTestId('bookmark-video')).toHaveCount(2)

  await nav.getByRole('button', { name: /Записи/ }).click()
  await expect(page).toHaveURL(/type=posts/)
  await expect(cards(page)).toHaveCount(2)
  const first = cards(page).first()
  await expect(first).toContainText('sakura')
  await expect(first).toContainText('Фрирен')
  await expect(first.getByRole('link', { name: 'sakura' })).toHaveAttribute('href', '/profile/10')
  // Запись сообщества подписана сообществом
  await expect(cards(page).nth(1).getByRole('link', { name: 'Аниме-музыка' })).toHaveAttribute('href', '/community/5')

  // Клик по карточке открывает запись окном поверх страницы
  await first.getByText('Фрирен').click()
  await expect(page).toHaveURL(/type=posts&post=101/)
  await page.goBack()

  await nav.getByRole('button', { name: /Статьи/ }).click()
  await expect(cards(page)).toHaveCount(1)
  await expect(cards(page).first()).toContainText('Как устроен мир «Ван-Пис»')

  await nav.getByRole('button', { name: /Видео/ }).click()
  await expect(page.getByTestId('bookmark-video')).toHaveCount(2)
  await expect(page.getByTestId('bookmark-video').first()).toContainText('AMV по Наруто')
  await expect(page.getByTestId('bookmark-video').first()).toContainText('naruto')

  // Выбранный фильтр сохраняется в адресе: открытие по ссылке сразу показывает фото
  await page.goto('/bookmarks?type=photos')
  await expect(page.getByTestId('bookmark-photo')).toHaveCount(3)
  await expect(filters(page).getByRole('button', { name: /Фото/ })).toHaveAttribute('aria-current', 'page')
  expect(errors).toEqual([])
})

test('закладки: «Убрать из закладок» для записи, фото и видео', async ({ page }) => {
  const s = fullState()
  const errors = await open(page, s, '/bookmarks?type=posts')

  const first = cards(page).filter({ hasText: 'Фрирен' })
  await first.getByRole('button', { name: 'Действия с закладкой' }).click()
  await page.getByRole('menuitem', { name: 'Убрать из закладок' }).click()
  await expect(cards(page)).toHaveCount(1)
  await expect(filters(page).getByRole('button', { name: /Записи\s*1/ })).toBeVisible()
  expect(s.calls.find((c) => c.op === 'BOOKMARK_POST')?.variables).toEqual({ id: 101, bookmarked: false })

  await filters(page).getByRole('button', { name: /Фото/ }).click()
  await page.getByTestId('bookmark-photo').first().getByRole('button', { name: 'Действия с закладкой' }).click()
  await page.getByRole('menuitem', { name: 'Убрать из закладок' }).click()
  await expect(page.getByTestId('bookmark-photo')).toHaveCount(2)
  expect(s.calls.find((c) => c.op === 'SAVE_PHOTO')?.variables).toEqual({ source: 'POST', id: 201, saved: false })

  await filters(page).getByRole('button', { name: /Видео/ }).click()
  await page.getByTestId('bookmark-video').first().getByRole('button', { name: 'Действия с закладкой' }).click()
  await page.getByRole('menuitem', { name: 'Убрать из закладок' }).click()
  await expect(page.getByTestId('bookmark-video')).toHaveCount(1)
  expect(s.calls.find((c) => c.op === 'SAVE_VIDEO')?.variables).toEqual({ id: 301, saved: false })

  await expect(filters(page).getByRole('button', { name: /Все\s*5/ })).toBeVisible()
  expect(errors).toEqual([])
})

test('закладки: поиск по записям и видео', async ({ page }) => {
  const s = fullState()
  const errors = await open(page, s)
  const search = page.getByPlaceholder('Поиск по закладкам')

  await search.fill('фрирен')
  await expect(cards(page)).toHaveCount(1)
  await expect(cards(page).first()).toContainText('Фрирен')
  await expect(page.getByTestId('bookmark-video')).toHaveCount(0)

  // По автору и названию видео
  await search.fill('naruto')
  await expect(cards(page)).toHaveCount(1)
  await expect(page.getByTestId('bookmark-video')).toHaveCount(1)

  await search.fill('ван-пис')
  await expect(cards(page)).toHaveCount(1)
  await expect(cards(page).first()).toContainText('Как устроен мир')

  await search.fill('нет такого')
  await expect(page.getByText('По запросу «нет такого» ничего не нашлось')).toBeVisible()
  await page.getByRole('button', { name: 'Очистить поиск' }).click()
  await expect(search).toHaveValue('')
  await expect(page.getByRole('region', { name: 'Фото' })).toBeVisible()
  expect(errors).toEqual([])
})

test('закладки: пустые состояния у каждого фильтра', async ({ page }) => {
  const s = emptyState()
  const errors = await open(page, s)
  const empty = page.getByTestId('bookmarks-empty')

  await expect(empty).toContainText('Здесь появится всё, что вы сохраните')
  const texts: [RegExp, string][] = [
    [/Записи/, 'Сохранённых записей пока нет'],
    [/Статьи/, 'Сохранённых статей пока нет'],
    [/Фото/, 'Сохранённых фото пока нет'],
    [/Видео/, 'Сохранённых видео пока нет'],
  ]
  for (const [name, text] of texts) {
    await filters(page).getByRole('button', { name }).click()
    await expect(empty).toContainText(text)
  }
  expect(errors).toEqual([])
})

test('закладки: на мобильной ширине фильтры — вкладки над списком, без горизонтальной прокрутки', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const s = fullState()
  const errors = await open(page, s)

  const nav = filters(page)
  await expect(nav).toBeVisible()
  const navBox = await nav.boundingBox()
  const listBox = await page.getByRole('region', { name: 'Записи' }).boundingBox()
  expect(navBox && listBox && navBox.y < listBox.y).toBeTruthy()

  for (const type of ['all', 'posts', 'photos', 'videos']) {
    await page.goto(`/bookmarks?type=${type}`)
    await expect(nav).toBeVisible()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow, `горизонтальная прокрутка на фильтре ${type}`).toBeLessThanOrEqual(0)
  }

  await nav.getByRole('button', { name: /Видео/ }).click()
  await expect(page.getByTestId('bookmark-video')).toHaveCount(2)
  expect(errors).toEqual([])
})

// Скриншоты для отчёта: BOOKMARKS_SHOTS=<папка> npx playwright test bookmarks -g скриншоты
test('закладки: скриншоты', async ({ page }) => {
  const dir = process.env.BOOKMARKS_SHOTS
  test.skip(!dir, 'нужна папка BOOKMARKS_SHOTS')
  const prefix = process.env.BOOKMARKS_SHOTS_PREFIX ?? 'after'
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.addInitScript(() =>
    sessionStorage.setItem('dark_mode', JSON.stringify({ state: { theme: 'dark' }, version: 0 })),
  )
  const s = fullState()
  await open(page, s)
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${dir}/${prefix}-desktop-all.png`, fullPage: true })
  await page.goto('/bookmarks?type=posts')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${dir}/${prefix}-desktop-posts.png` })
  const menu = page.getByRole('button', { name: 'Действия с закладкой' }).first()
  if (await menu.count()) {
    await menu.click()
    await page.screenshot({ path: `${dir}/${prefix}-desktop-menu.png` })
    await page.keyboard.press('Escape')
  }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto('/bookmarks')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${dir}/${prefix}-mobile-all.png` })
  await page.goto('/bookmarks?type=photos')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${dir}/${prefix}-mobile-photos.png` })
})
