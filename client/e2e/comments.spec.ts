import { expect, test } from '@playwright/test'
import type { Locator, Page, Route } from '@playwright/test'

/**
 * Комментарии к записи на подменённом GraphQL, как во ВКонтакте: ветки ответов «имя → имя»
 * с «Показать ещё N ответов», ответ на конкретный комментарий, правка своего с пометкой
 * «изменено», удаление корня с ответами («Комментарий удалён»). Запись открывается окном (?post=).
 */

const MINUTE = 60_000
const NOW = Date.now()

const owner = (id: number, login: string) => ({ __typename: 'Owner', id, login, avatar: '' })

const ME = owner(2, 'Admin')
const SAKURA = owner(10, 'sakura')
const NARUTO = owner(11, 'naruto')
const HINATA = owner(12, 'hinata')
const USERS = [ME, SAKURA, NARUTO, HINATA]

const POST_ID = 101

interface StoredComment {
  id: number
  text: string
  date: number
  userId: number
  rootId: number | null
  parentId: number | null
  replyToId: number | null
  editedAt: number | null
  deleted: boolean
}

interface State {
  comments: StoredComment[]
  nextId: number
  calls: { op: string; variables: Record<string, unknown> }[]
}

const stored = (
  id: number,
  userId: number,
  text: string,
  minutesAgo: number,
  reply?: { rootId: number; parentId: number; to: number },
): StoredComment => ({
  id,
  text,
  date: NOW - minutesAgo * MINUTE,
  userId,
  rootId: reply?.rootId ?? null,
  parentId: reply?.parentId ?? null,
  replyToId: reply?.to ?? null,
  editedAt: null,
  deleted: false,
})

const initialState = (): State => ({
  comments: [
    stored(1, NARUTO.id, 'Кто уже посмотрел новую серию?', 60),
    stored(2, SAKURA.id, 'Я! Анимация шикарная', 55, { rootId: 1, parentId: 1, to: NARUTO.id }),
    stored(3, HINATA.id, 'Музыка тоже', 50, { rootId: 1, parentId: 2, to: SAKURA.id }),
    stored(4, NARUTO.id, 'Согласен с обеими', 45, { rootId: 1, parentId: 3, to: HINATA.id }),
    stored(5, SAKURA.id, 'Ждём следующую', 40, { rootId: 1, parentId: 4, to: NARUTO.id }),
    stored(6, HINATA.id, 'До пятницы далеко', 35, { rootId: 1, parentId: 5, to: SAKURA.id }),
    stored(7, ME.id, 'Мой комментарий к записи', 20),
    stored(8, NARUTO.id, 'Отвечаю тебе', 10, { rootId: 7, parentId: 7, to: ME.id }),
  ],
  nextId: 100,
  calls: [],
})

const find = (s: State, id: unknown) => {
  const c = s.comments.find((x) => x.id === id)
  if (!c) throw new Error(`нет комментария ${String(id)}`)
  return c
}

const userOf = (id: number | null) => USERS.find((u) => u.id === id) ?? null

const view = (s: State, c: StoredComment, withReplies: boolean) => {
  const replies = s.comments.filter((r) => r.rootId === c.id)
  return {
    __typename: 'Comment',
    id: c.id,
    text: c.deleted ? '' : c.text,
    date: c.date,
    postId: POST_ID,
    rootId: c.rootId,
    parentId: c.parentId,
    editedAt: c.editedAt,
    deleted: c.deleted,
    repliesCount: c.rootId == null ? replies.length : 0,
    user: c.deleted ? null : userOf(c.userId),
    replyTo: userOf(c.replyToId),
    ...(withReplies ? { replies: replies.slice(0, 3).map((r) => view(s, r, false)) } : {}),
  }
}

const post = () => ({
  __typename: 'Post',
  id: POST_ID,
  description: 'Обсуждаем новую серию «Фрирен»',
  date: NOW - 2 * 60 * MINUTE,
  images: [],
  videos: [],
  user: SAKURA,
  likesCount: 3,
  liked: false,
  commentsCount: 8,
  editedAt: null,
  pinned: false,
  archived: false,
  views: 10,
  repostsCount: 0,
  bookmarked: true,
  repostDeleted: false,
  article: null,
  community: null,
  music: [],
  repostOf: null,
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
        refresh: { __typename: 'User', ...ME, email: 'admin@example.com', isActivated: true, isAdmin: false },
      }
      break
    case 'BOOKMARKS':
      data = { getBookmarks: [] }
      break
    case 'GET_SAVED_PHOTOS':
      data = { getSavedPhotos: [] }
      break
    case 'GET_SAVED_VIDEOS':
      data = { getSavedVideos: [] }
      break
    case 'GET_POST':
      data = { getPost: post() }
      break
    case 'COMMENTS': {
      const limit = Number(variables.limit)
      const page = Number(variables.page)
      const roots = s.comments.filter((c) => c.rootId == null).sort((a, b) => b.id - a.id)
      data = { getComments: roots.slice(page * limit, page * limit + limit).map((c) => view(s, c, true)) }
      break
    }
    case 'COMMENT_REPLIES': {
      const limit = Number(variables.limit)
      const page = Number(variables.page)
      const replies = s.comments.filter((c) => c.rootId === Number(variables.commentId))
      data = { getCommentReplies: replies.slice(page * limit, page * limit + limit).map((c) => view(s, c, false)) }
      break
    }
    case 'ADD_COMMENT': {
      const parent = s.comments.find((c) => c.id === variables.replyTo)
      const c = stored(
        s.nextId++,
        ME.id,
        String(variables.text),
        0,
        parent && {
          rootId: parent.rootId ?? parent.id,
          parentId: parent.id,
          to: parent.userId,
        },
      )
      s.comments.push(c)
      data = { addComment: view(s, c, false) }
      break
    }
    case 'EDIT_COMMENT': {
      const c = find(s, variables.id)
      c.text = String(variables.text)
      c.editedAt = Date.now()
      data = { editComment: view(s, c, false) }
      break
    }
    case 'REMOVE_COMMENT': {
      const c = find(s, variables.id)
      if (c.rootId == null && s.comments.some((r) => r.rootId === c.id)) c.deleted = true
      else s.comments = s.comments.filter((x) => x.id !== c.id)
      data = { removeComment: true }
      break
    }
  }
  if (!data) {
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: null }) })
    return
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

const open = async (page: Page, s: State) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('**/graphql', mockGraphql(s))
  await page.route('**/storage/**', (route) => route.fulfill({ status: 404, body: '' }))
  await page.goto(`/bookmarks?type=posts&post=${POST_ID}`)
  await expect(page.getByText('Обсуждаем новую серию «Фрирен»')).toBeVisible()
  await expect(threads(page)).toHaveCount(2)
  return errors
}

const threads = (page: Page) => page.getByTestId('comment-thread')
const comment = (scope: Page | Locator, id: number) => scope.locator(`[data-testid="comment"][data-comment-id="${id}"]`)

test('комментарии: ветки ответов «имя → имя» и «Показать ещё N ответов»', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)

  // Корневые — новые сверху; в первой ветке видны три первых ответа из пяти
  const thread = threads(page).nth(1)
  await expect(comment(thread, 1)).toContainText('Кто уже посмотрел новую серию?')
  await expect(thread.getByTestId('comment')).toHaveCount(4)
  const reply = comment(thread, 3)
  await expect(reply).toContainText('hinata')
  await expect(reply).toContainText('→')
  await expect(reply.getByRole('link', { name: 'sakura' })).toHaveAttribute('href', '/profile/10')

  await thread.getByRole('button', { name: 'Показать ещё 2 ответа' }).click()
  await expect(thread.getByTestId('comment')).toHaveCount(6)
  await expect(comment(thread, 6)).toContainText('До пятницы далеко')
  await expect(thread.getByRole('button', { name: /Показать ещё/ })).toHaveCount(0)
  expect(s.calls.find((c) => c.op === 'COMMENT_REPLIES')?.variables).toEqual({ commentId: 1, limit: 20, page: 0 })
  expect(errors).toEqual([])
})

test('комментарии: ответ на конкретный комментарий встаёт в его ветку', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const thread = threads(page).nth(1)

  await comment(thread, 2).getByRole('button', { name: 'Ответить' }).click()
  await expect(thread.getByText('Ответ для')).toContainText('sakura')
  const input = thread.getByPlaceholder('Ваш ответ…')
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('sakura, ')
  await input.pressSequentially('согласна!')
  await thread.getByRole('button', { name: 'Ответить', exact: true }).last().click()

  const mine = comment(thread, 100)
  await expect(mine).toContainText('sakura, согласна!')
  await expect(mine.getByRole('link', { name: 'Admin' })).toBeVisible()
  await expect(mine.getByRole('link', { name: 'sakura' })).toHaveAttribute('href', '/profile/10')
  await expect(thread.getByPlaceholder('Ваш ответ…')).toHaveCount(0)
  expect(s.calls.find((c) => c.op === 'ADD_COMMENT')?.variables).toEqual({
    postId: POST_ID,
    text: 'sakura, согласна!',
    replyTo: 2,
  })

  // Обычный комментарий — без адресата, наверх списка
  await page.getByPlaceholder('Написать комментарий…').fill('Отличная запись')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(threads(page)).toHaveCount(3)
  await expect(comment(threads(page).first(), 101)).toContainText('Отличная запись')
  expect(s.calls.filter((c) => c.op === 'ADD_COMMENT')[1].variables).toEqual({
    postId: POST_ID,
    text: 'Отличная запись',
    replyTo: null,
  })
  expect(errors).toEqual([])
})

test('комментарии: правка своего с пометкой «изменено»', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const mine = comment(page, 7)

  // Чужой комментарий править нельзя
  await expect(comment(page, 8).getByRole('button', { name: 'Изменить' })).toHaveCount(0)
  await expect(mine.getByText('изменено')).toHaveCount(0)

  await mine.getByRole('button', { name: 'Изменить' }).click()
  const box = mine.getByPlaceholder('Текст комментария')
  await expect(box).toHaveValue('Мой комментарий к записи')
  // Escape отменяет правку
  await box.press('Escape')
  await expect(mine.getByPlaceholder('Текст комментария')).toHaveCount(0)

  await mine.getByRole('button', { name: 'Изменить' }).click()
  await mine.getByPlaceholder('Текст комментария').fill('Мой исправленный комментарий')
  await mine.getByRole('button', { name: 'Сохранить' }).click()
  await expect(mine).toContainText('Мой исправленный комментарий')
  await expect(mine.getByText('изменено')).toBeVisible()
  expect(s.calls.find((c) => c.op === 'EDIT_COMMENT')?.variables).toEqual({
    id: 7,
    text: 'Мой исправленный комментарий',
  })
  // Ответ в ветке на месте
  await expect(comment(page, 8)).toContainText('Отвечаю тебе')
  expect(errors).toEqual([])
})

test('комментарии: удалённый корень с ответами — «Комментарий удалён», ответы остаются', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const thread = threads(page).first()

  // Удалить можно только свой (запись чужая)
  await expect(comment(thread, 8).getByRole('button', { name: 'Удалить' })).toHaveCount(0)
  await comment(thread, 7).getByRole('button', { name: 'Удалить' }).click()
  await expect(comment(thread, 7)).toContainText('Комментарий удалён')
  await expect(comment(thread, 7).getByRole('button')).toHaveCount(0)
  await expect(comment(thread, 8)).toContainText('Отвечаю тебе')
  expect(s.calls.find((c) => c.op === 'REMOVE_COMMENT')?.variables).toEqual({ id: 7 })

  // После перезагрузки — то же самое
  await page.reload()
  await expect(threads(page)).toHaveCount(2)
  await expect(comment(threads(page).first(), 7)).toContainText('Комментарий удалён')
  await expect(comment(threads(page).first(), 8)).toContainText('Отвечаю тебе')
  expect(errors).toEqual([])
})
