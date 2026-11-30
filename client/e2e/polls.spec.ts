import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/**
 * Опросы в записях на подменённом GraphQL: голос в опросе с одним ответом и его отмена,
 * несколько ответов и список проголосовавших, завершённый опрос, создание записи с опросом.
 */

const HOUR = 3_600_000
const NOW = Date.now()

const owner = (id: number, login: string) => ({ __typename: 'Owner', id, login, avatar: '' })
const ME = owner(2, 'Admin')
const SAKURA = owner(10, 'sakura')
const NARUTO = owner(11, 'naruto')

interface Option {
  id: number
  text: string
  votes: number
}

interface PollState {
  id: number
  postId: number
  question: string
  anonymous: boolean
  multiple: boolean
  endsAt: number | null
  closed: boolean
  votersCount: number
  myVotes: number[]
  options: Option[]
}

const pollOf = (p: PollState) => ({
  __typename: 'Poll',
  ...p,
  options: p.options.map((o) => ({ __typename: 'PollOption', ...o })),
})

const post = (id: number, text: string, user: ReturnType<typeof owner>, poll: PollState | null) => ({
  __typename: 'Post',
  id,
  description: text,
  date: NOW - HOUR,
  images: [],
  videos: [],
  user,
  likesCount: 0,
  liked: false,
  commentsCount: 0,
  editedAt: null,
  pinned: false,
  archived: false,
  views: 3,
  repostsCount: 0,
  bookmarked: false,
  repostDeleted: false,
  article: null,
  community: null,
  music: [],
  poll: poll ? pollOf(poll) : null,
  repostOf: null,
})

interface State {
  polls: PollState[]
  created: ReturnType<typeof post>[]
  calls: { op: string; variables: Record<string, unknown> }[]
}

const initialState = (): State => ({
  polls: [
    {
      id: 1,
      postId: 101,
      question: 'Лучшее аниме сезона?',
      anonymous: false,
      multiple: false,
      endsAt: NOW + 48 * HOUR,
      closed: false,
      votersCount: 3,
      myVotes: [],
      options: [
        { id: 11, text: 'Фрирен', votes: 2 },
        { id: 12, text: 'Магическая битва', votes: 1 },
        { id: 13, text: 'Монолог фармацевта', votes: 0 },
      ],
    },
    {
      id: 2,
      postId: 102,
      question: 'Что смотрим на выходных?',
      anonymous: false,
      multiple: true,
      endsAt: null,
      closed: false,
      votersCount: 1,
      myVotes: [],
      options: [
        { id: 21, text: 'Ковбой Бибоп', votes: 1 },
        { id: 22, text: 'Евангелион', votes: 0 },
        { id: 23, text: 'Гинтама', votes: 1 },
      ],
    },
    {
      id: 3,
      postId: 103,
      question: 'Нужен ли второй сезон?',
      anonymous: true,
      multiple: false,
      endsAt: NOW - HOUR,
      closed: true,
      votersCount: 4,
      myVotes: [],
      options: [
        { id: 31, text: 'Да', votes: 3 },
        { id: 32, text: 'Нет', votes: 1 },
      ],
    },
  ],
  created: [],
  calls: [],
})

const feed = (s: State) => [
  ...s.created,
  post(101, 'Голосуем за сезон', SAKURA, s.polls[0]),
  post(102, '', NARUTO, s.polls[1]),
  post(103, 'Итоги прошлого опроса', SAKURA, s.polls[2]),
]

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
    case 'POSTS':
      data = { getPosts: Number(variables.page) === 0 ? feed(s) : [] }
      break
    case 'PROFILE':
      data = {
        getUser: {
          __typename: 'User',
          ...ME,
          status: '',
          city: '',
          work: '',
          education: '',
          about: '',
          website: '',
          birthDate: null,
          backgroundImage: '',
        },
        getFriendState: {
          __typename: 'FriendState',
          status: 'none',
          friendsCount: 0,
          subscribersCount: 0,
          subscriptionsCount: 0,
        },
        photosCount: 0,
        videosCount: 0,
      }
      break
    case 'USER_COMMUNITIES':
      data = { getUserCommunities: { __typename: 'UserCommunities', total: 0, items: [] } }
      break
    case 'POST_BY_USER':
      data = { getPostsByUser: Number(variables.page) === 0 ? s.created : [] }
      break
    case 'VOTE_POLL': {
      const poll = s.polls.find((p) => p.id === variables.pollId)!
      const ids = variables.optionIds as number[]
      poll.myVotes = [...ids].sort((a, b) => a - b)
      poll.votersCount += 1
      for (const o of poll.options) if (ids.includes(o.id)) o.votes += 1
      data = { votePoll: pollOf(poll) }
      break
    }
    case 'RETRACT_POLL_VOTE': {
      const poll = s.polls.find((p) => p.id === variables.pollId)!
      for (const o of poll.options) if (poll.myVotes.includes(o.id)) o.votes -= 1
      poll.myVotes = []
      poll.votersCount -= 1
      data = { retractPollVote: pollOf(poll) }
      break
    }
    case 'POLL_VOTERS': {
      const voters: Record<number, ReturnType<typeof owner>[]> = {
        21: [ME, SAKURA],
        23: [ME, NARUTO],
        11: [NARUTO, SAKURA],
      }
      data = { pollVoters: voters[Number(variables.optionId)] ?? [] }
      break
    }
    case 'CREATE_POST': {
      const input = variables.poll as { question: string; options: string[]; anonymous: boolean; multiple: boolean }
      const poll: PollState = {
        id: 9,
        postId: 900,
        question: input.question,
        anonymous: input.anonymous,
        multiple: input.multiple,
        endsAt: null,
        closed: false,
        votersCount: 0,
        myVotes: [],
        options: input.options.map((text, i) => ({ id: 90 + i, text, votes: 0 })),
      }
      s.polls.push(poll)
      const created = post(900, String(variables.description ?? ''), ME, poll)
      s.created.unshift(created)
      data = { createPost: created }
      break
    }
  }
  if (!data) {
    // Остальное страницам не нужно: пустой ответ без сети (настоящий сервер не трогаем)
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {} }) })
    return
  }
  await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data }) })
}

const open = async (page: Page, s: State, path = '/feed') => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.route('**/graphql', mockGraphql(s))
  await page.route('**/storage/**', (route) => route.fulfill({ status: 404, body: '' }))
  await page.goto(path)
  return errors
}

const pollOfPost = (page: Page, question: string) => page.getByTestId('poll').filter({ hasText: question })

test('опрос с одним ответом: голос, полосы с процентами, свой выбор и отмена голоса', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const poll = pollOfPost(page, 'Лучшее аниме сезона?')
  await expect(poll).toBeVisible()
  await expect(poll).toContainText('Публичный опрос')
  await expect(poll).toContainText('3 человека проголосовали')
  await expect(poll).toContainText('До ')

  // До голосования — кнопки вариантов, итогов не видно
  await expect(poll.getByRole('button', { name: 'Фрирен' })).toBeVisible()
  await expect(poll).not.toContainText('%')

  await poll.getByRole('button', { name: 'Магическая битва' }).click()
  expect(s.calls.find((c) => c.op === 'VOTE_POLL')?.variables).toEqual({ pollId: 1, optionIds: [12] })

  // После — полосы: 2 из 4 и 2 из 4, свой выбор отмечен
  await expect(poll).toContainText('4 человека проголосовали')
  await expect(poll.getByRole('button', { name: /Фрирен\s*50%\s*2/ })).toBeVisible()
  await expect(poll.getByRole('button', { name: /Магическая битва\s*Ваш выбор\s*50%\s*2/ })).toBeVisible()
  await expect(poll.getByRole('button', { name: /Монолог фармацевта\s*0%\s*0/ })).toBeVisible()
  await expect(poll.getByLabel('Ваш выбор')).toHaveCount(1)

  await poll.getByRole('button', { name: 'Отменить голос' }).click()
  expect(s.calls.find((c) => c.op === 'RETRACT_POLL_VOTE')?.variables).toEqual({ pollId: 1 })
  await expect(poll).toContainText('3 человека проголосовали')
  await expect(poll.getByRole('button', { name: 'Магическая битва' })).toBeVisible()
  await expect(poll).not.toContainText('%')
  expect(errors).toEqual([])
})

test('несколько ответов: галочки, «Проголосовать» и список проголосовавших за вариант', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const poll = pollOfPost(page, 'Что смотрим на выходных?')
  await expect(poll).toContainText('несколько ответов')

  const vote = poll.getByRole('button', { name: 'Проголосовать' })
  await expect(vote).toBeDisabled()
  await poll.getByLabel('Ковбой Бибоп').check()
  await poll.getByLabel('Гинтама').check()
  await vote.click()
  expect(s.calls.find((c) => c.op === 'VOTE_POLL')?.variables).toEqual({ pollId: 2, optionIds: [21, 23] })

  // Проценты — от числа проголосовавших (2): у выбранных по 100%
  await expect(poll).toContainText('2 человека проголосовали')
  await expect(poll.getByRole('button', { name: /Ковбой Бибоп\s*Ваш выбор\s*100%\s*2/ })).toBeVisible()
  await expect(poll.getByRole('button', { name: /Евангелион\s*0%\s*0/ })).toBeDisabled()
  await expect(poll.getByLabel('Ваш выбор')).toHaveCount(2)

  // Публичный опрос: по клику — кто голосовал
  await poll.getByRole('button', { name: /Гинтама/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Гинтама')
  const voters = dialog.getByTestId('poll-voters')
  await expect(voters.getByRole('link', { name: 'Admin' })).toHaveAttribute('href', '/profile/2')
  await expect(voters.getByRole('link', { name: 'naruto' })).toHaveAttribute('href', '/profile/11')
  expect(s.calls.find((c) => c.op === 'POLL_VOTERS')?.variables).toMatchObject({ optionId: 23 })
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  expect(errors).toEqual([])
})

test('завершённый анонимный опрос: только итоги, без голосования, отмены и списка', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s)
  const poll = pollOfPost(page, 'Нужен ли второй сезон?')
  await expect(poll).toContainText('Анонимный опрос')
  await expect(poll).toContainText('Опрос завершён')
  await expect(poll).toContainText('4 человека проголосовали')
  await expect(poll.getByRole('button', { name: /Да\s*75%\s*3/ })).toBeDisabled()
  await expect(poll.getByRole('button', { name: /Нет\s*25%\s*1/ })).toBeDisabled()
  await expect(poll.getByRole('button', { name: 'Отменить голос' })).toHaveCount(0)
  expect(s.calls.some((c) => c.op === 'VOTE_POLL' || c.op === 'POLL_VOTERS')).toBe(false)
  expect(errors).toEqual([])
})

test('новая запись с опросом: вопрос, варианты, настройки — и опрос сразу в записи', async ({ page }) => {
  const s = initialState()
  const errors = await open(page, s, '/profile/2')
  await page.getByRole('button', { name: '＋ Создать ⌄' }).click()
  await page.getByText('Пост', { exact: true }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()

  await dialog.getByRole('button', { name: /Опрос/ }).click()
  const editor = dialog.getByTestId('poll-editor')
  await expect(editor).toBeVisible()
  const publish = dialog.getByRole('button', { name: 'Опубликовать' })
  // Пустой опрос отправить нельзя
  await expect(publish).toBeDisabled()
  await expect(dialog).toContainText('Напишите вопрос опроса')

  await editor.getByLabel('Вопрос опроса').fill('Какой опенинг лучше?')
  await editor.getByLabel('Вариант 1').fill('Первый')
  await expect(dialog).toContainText('Добавьте хотя бы 2 варианта ответа')
  await editor.getByLabel('Вариант 2').fill('Второй')
  await editor.getByRole('button', { name: /Добавить вариант/ }).click()
  await editor.getByLabel('Вариант 3').fill('  Третий  ')
  await editor.getByLabel('Выбор нескольких вариантов').check()
  await expect(publish).toBeEnabled()
  await publish.click()

  await expect(dialog).toHaveCount(0)
  const sent = s.calls.find((c) => c.op === 'CREATE_POST')?.variables
  expect(sent?.poll).toEqual({
    question: 'Какой опенинг лучше?',
    options: ['Первый', 'Второй', 'Третий'],
    anonymous: false,
    multiple: true,
    endsAt: null,
  })
  const poll = pollOfPost(page, 'Какой опенинг лучше?')
  await expect(poll).toBeVisible()
  await expect(poll.getByLabel('Третий')).toBeVisible()
  await expect(poll).toContainText('Пока никто не голосовал')

  // Черновик опроса сброшен: в новом окне опроса нет
  await page.getByRole('button', { name: '＋ Создать ⌄' }).click()
  await page.getByText('Пост', { exact: true }).click()
  await expect(page.getByRole('dialog').getByTestId('poll-editor')).toHaveCount(0)
  expect(errors).toEqual([])
})

test('опрос на мобильной ширине: без горизонтальной прокрутки', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const s = initialState()
  const errors = await open(page, s)
  const poll = pollOfPost(page, 'Лучшее аниме сезона?')
  await poll.getByRole('button', { name: 'Фрирен' }).click()
  await expect(poll.getByRole('button', { name: /Фрирен\s*Ваш выбор/ })).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(overflow).toBeLessThanOrEqual(0)
  expect(errors).toEqual([])
})

// Скриншоты для отчёта: POLLS_SHOTS=<папка> npx playwright test polls -g скриншоты
test('опросы: скриншоты', async ({ page }) => {
  const dir = process.env.POLLS_SHOTS
  test.skip(!dir, 'нужна папка POLLS_SHOTS')
  await page.emulateMedia({ colorScheme: 'dark' })
  const s = initialState()
  await open(page, s)
  await pollOfPost(page, 'Лучшее аниме сезона?').getByRole('button', { name: 'Фрирен' }).click()
  await page.waitForTimeout(600)
  await page.screenshot({ path: `${dir}/polls-feed.png`, fullPage: true })
})
