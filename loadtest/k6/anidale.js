/**
 * Нагрузочный тест AniDale. Сервер — чёрный ящик: GraphQL по HTTP, поэтому тот же сценарий
 * без изменений гоняется против Node и против Go.
 *
 * Одна итерация — один просмотр страницы: набор запросов, который шлёт настоящая страница клиента.
 * Тексты запросов — из ../queries.json (заморожены из клиента), данные — из ../fixtures.json (seed.ts).
 *
 *   k6 run -e TARGET=node -e PROFILE=load loadtest/k6/anidale.js
 *
 * Переменные:
 *   BASE_URL — адрес сервера, по умолчанию http://localhost:5000 (мимо nginx: у него свой limit_req)
 *   BASE_URLS — несколько процессов через запятую: запросы делятся между ними по очереди
 *   TARGET   — метка для файла результатов: node, go…
 *   PROFILE  — smoke | load | stress | soak (см. PROFILES ниже)
 *   RATE     — для load/soak: просмотров страниц в секунду на плато
 */
import { check } from 'k6'
import { SharedArray } from 'k6/data'
import http from 'k6/http'
import { Counter, Rate, Trend } from 'k6/metrics'

const BASE_URL = __ENV.BASE_URL || 'http://localhost:5000'
/** Несколько процессов сервера без балансировщика: BASE_URLS=http://localhost:5000,http://localhost:5001 */
const BASE_URLS = (__ENV.BASE_URLS || BASE_URL).split(',').map((url) => url.trim())
const TARGET = __ENV.TARGET || 'node'
const PROFILE = __ENV.PROFILE || 'smoke'
const RATE = Number(__ENV.RATE) || 100
/** Профиль breakpoint: поток растёт от from до to страниц/с за seconds секунд. */
const BREAKPOINT = { from: 150, to: Number(__ENV.MAX_RATE) || 650, seconds: 300 }

const QUERIES = JSON.parse(open('../queries.json'))
const FIXTURES = JSON.parse(open('../fixtures.json'))
const users = new SharedArray('users', () => FIXTURES.users)
const postIds = new SharedArray('posts', () => FIXTURES.postIds)
const releaseIds = new SharedArray('releases', () => FIXTURES.releaseIds)
const genreIds = new SharedArray('genres', () => FIXTURES.genreIds)
const episodes = FIXTURES.episodes

// ---------- Профили нагрузки ----------

/**
 * Открытая модель (arrival-rate): сервер получает заданный поток страниц независимо от того,
 * как быстро отвечает. Так задержки Node и Go сравниваются при одинаковой нагрузке,
 * а медленный сервер не «разгружает» себя, заставляя виртуальных пользователей ждать.
 */
const PROFILES = {
  // Проверка, что всё работает: один пользователь, полминуты
  smoke: { executor: 'constant-vus', vus: 1, duration: '30s' },
  // Обычный день: разгон до RATE страниц/с, плато, спад
  load: {
    executor: 'ramping-arrival-rate',
    startRate: Math.ceil(RATE / 10),
    timeUnit: '1s',
    preAllocatedVUs: 100,
    maxVUs: 2000,
    stages: [
      { target: RATE, duration: '1m' },
      { target: RATE, duration: '3m' },
      { target: 0, duration: '20s' },
    ],
  },
  // Поиск предела: ступени нагрузки, пока задержки и ошибки не уйдут вверх
  stress: {
    executor: 'ramping-arrival-rate',
    startRate: 50,
    timeUnit: '1s',
    preAllocatedVUs: 200,
    maxVUs: 4000,
    stages: [
      { target: 100, duration: '30s' },
      { target: 100, duration: '1m' },
      { target: 250, duration: '30s' },
      { target: 250, duration: '1m' },
      { target: 500, duration: '30s' },
      { target: 500, duration: '1m' },
      { target: 800, duration: '30s' },
      { target: 800, duration: '1m' },
      { target: 0, duration: '20s' },
    ],
  },
  // Точка отказа: плавный рост потока, тест сам останавливается, когда p95 уходит за секунду.
  // Поток в момент остановки — предел сервера (печатается в итогах): главное число для сравнения
  breakpoint: {
    executor: 'ramping-arrival-rate',
    startRate: BREAKPOINT.from,
    timeUnit: '1s',
    preAllocatedVUs: 200,
    maxVUs: 4000,
    stages: [{ target: BREAKPOINT.to, duration: `${BREAKPOINT.seconds}s` }],
  },
  // Ровный поток RATE страниц/с минуту: замерить расход ресурсов на заданной нагрузке
  steady: { executor: 'constant-arrival-rate', rate: RATE, timeUnit: '1s', duration: '1m', preAllocatedVUs: 200, maxVUs: 3000 },
  // Длительная работа: утечки памяти, рост соединений с базой
  soak: {
    executor: 'constant-arrival-rate',
    rate: Math.ceil(RATE / 2),
    timeUnit: '1s',
    duration: '30m',
    preAllocatedVUs: 100,
    maxVUs: 1000,
  },
}

if (!PROFILES[PROFILE]) throw new Error(`Неизвестный PROFILE=${PROFILE}: ${Object.keys(PROFILES).join(', ')}`)

export const options = {
  scenarios: { pages: { ...PROFILES[PROFILE], exec: 'page' } },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    gql_errors: ['rate<0.01'],
    http_req_duration: ['p(95)<500', 'p(99)<1500'],
    page_duration: ['p(95)<1500'],
  },
  ...(PROFILE === 'breakpoint'
    ? {
        thresholds: {
          http_req_duration: [{ threshold: 'p(95)<1000', abortOnFail: true, delayAbortEval: '10s' }],
          http_req_failed: [{ threshold: 'rate<0.05', abortOnFail: true, delayAbortEval: '10s' }],
        },
      }
    : {}),
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  // Значения тегов op и page ограничены списками ниже: метрики не разрастаются
  systemTags: ['status', 'method', 'name', 'scenario', 'expected_response'],
}

// ---------- Метрики ----------

const gqlErrors = new Rate('gql_errors')
const gqlErrorCount = new Counter('gql_error_count')
const pageDuration = new Trend('page_duration', true)

// ---------- Помощники ----------

const pick = (list) => list[Math.floor(Math.random() * list.length)]
const randomInt = (min, max) => min + Math.floor(Math.random() * (max - min + 1))
const DAY = 86_400_000

/**
 * Один GraphQL-запрос. GraphQL отвечает 200 и на ошибки, поэтому смотрим ещё и поле errors.
 * guest: REFRESH у гостя штатно отвечает «Вы не авторизованы» — так же, как настоящему клиенту.
 */
const gql = (op, variables, token, page, { guest = false } = {}) => {
  const query = QUERIES[op]
  if (!query) throw new Error(`Нет операции ${op} в queries.json`)
  const headers = { 'Content-Type': 'application/json' }
  if (token) headers.Cookie = `refreshToken=${token}`
  const base = BASE_URLS[(__VU + __ITER) % BASE_URLS.length]
  const res = http.post(`${base}/graphql`, JSON.stringify({ query, variables }), {
    headers,
    tags: { op, page, name: op },
  })
  let body = null
  try {
    body = res.json()
  } catch {
    body = null
  }
  const expectedGuestError = guest && body?.errors?.every((error) => /авториз/i.test(error.message))
  const failed = res.status !== 200 || !body || (Boolean(body.errors) && !expectedGuestError)
  gqlErrors.add(failed, { op, page })
  if (failed) {
    gqlErrorCount.add(1, { op, page })
    if (__ENV.DEBUG) console.warn(op, res.status, String(res.body).slice(0, 300))
  }
  check(res, { [`${op} ok`]: () => !failed })
  return body?.data ?? null
}

/** Страница целиком: запросы идут один за другим, время страницы — сумма. */
const visit = (page, run) => {
  const started = Date.now()
  run(page)
  pageDuration.add(Date.now() - started, { page })
}

// ---------- Страницы ----------

const homeRange = () => ({ from: Date.now() - DAY, to: Date.now() + DAY })

const PAGES = {
  // Гость на главной аниме
  guestAnimeHome: (page) => {
    gql('REFRESH', {}, null, page, { guest: true })
    gql('ANIME_HOME', homeRange(), null, page)
  },
  // Гость в каталоге с фильтрами
  guestCatalog: (page) => {
    gql('ANIME_FILTERS', {}, null, page)
    const filter = Math.random() < 0.5 ? { genreId: pick(genreIds) } : {}
    gql('ANIME_CATALOG', { filter, sort: pick(['new', 'title']), limit: 24, offset: pick([0, 0, 0, 24]) }, null, page)
  },
  // Гость на странице релиза
  guestRelease: (page) => {
    gql('ANIME_RELEASE', { id: pick(releaseIds) }, null, page)
  },
  // Вошедший: лента
  feed: (page, user) => {
    gql('REFRESH', {}, user.token, page)
    const data = gql('POSTS', { limit: 10, page: randomInt(1, 3) }, user.token, page)
    const ids = (data?.getPosts ?? []).map((post) => post.id)
    if (ids.length) gql('VIEW_POSTS', { ids }, user.token, page)
    gql('UNREAD_NOTIFICATIONS', {}, user.token, page)
    gql('STORIES', {}, user.token, page)
  },
  // Вошедший: чужой профиль
  profile: (page, user) => {
    const id = pick(users).id
    gql('PROFILE', { id }, user.token, page)
    gql('POST_BY_USER', { id, limit: 10, page: 1 }, user.token, page)
    gql('GET_FRIENDS', { id, limit: 6, offset: 0 }, user.token, page)
  },
  // Вошедший: комментарии к посту
  comments: (page, user) => {
    gql('COMMENTS', { postId: pick(postIds), limit: 10, page: 1 }, user.token, page)
  },
  // Вошедший: сообщения
  messages: (page, user) => {
    gql('CONVERSATIONS', {}, user.token, page)
    if (user.peers.length) gql('MESSAGES', { userId: pick(user.peers), limit: 30 }, user.token, page)
  },
  // Вошедший: уведомления
  notifications: (page, user) => {
    gql('NOTIFICATIONS', { limit: 20 }, user.token, page)
  },
  // Вошедший: поиск
  search: (page, user) => {
    gql('SEARCH', { query: pick(['аниме', 'серия', 'финал', 'озвучка']), type: 'posts', limit: 15, page: 1 }, user.token, page)
  },
  // Вошедший: главная аниме с «Продолжить просмотр»
  animeHome: (page, user) => {
    gql('ANIME_HOME', homeRange(), user.token, page)
    gql('ANIME_CONTINUE_WATCHING', { limit: 8 }, user.token, page)
  },
  // Вошедший смотрит серию: страница плеера и сохранение прогресса
  watch: (page, user) => {
    const releaseId = pick(releaseIds)
    gql('ANIME_RELEASE', { id: releaseId }, user.token, page)
    gql('ANIME_WATCH_PROGRESS', { releaseId }, user.token, page)
    gql(
      'SAVE_ANIME_WATCH_PROGRESS',
      { input: { releaseId, episodeId: pick(episodes[releaseId]), position: randomInt(0, 1400), duration: 1440 } },
      user.token,
      page,
    )
  },
  // Запись: сообщение собеседнику
  sendMessage: (page, user) => {
    if (user.peers.length) gql('SEND_MESSAGE', { to: pick(user.peers), text: `нагрузка ${Date.now()}` }, user.token, page)
  },
  // Запись: лайк
  like: (page, user) => {
    gql('SET_LIKE', { id: pick(postIds), liked: Math.random() < 0.7 }, user.token, page)
  },
}

/** Доля каждой страницы в общем потоке, примерно как у живого сайта: чтение сильно преобладает. */
const WEIGHTS = {
  guestAnimeHome: 10,
  guestCatalog: 8,
  guestRelease: 8,
  feed: 20,
  profile: 10,
  comments: 6,
  messages: 10,
  notifications: 5,
  search: 3,
  animeHome: 6,
  watch: 8,
  sendMessage: 3,
  like: 3,
}

const TOTAL_WEIGHT = Object.values(WEIGHTS).reduce((sum, weight) => sum + weight, 0)

/** Все операции, которые шлют страницы. */
const OPS = [
  'REFRESH',
  'ANIME_HOME',
  'ANIME_FILTERS',
  'ANIME_CATALOG',
  'ANIME_RELEASE',
  'ANIME_CONTINUE_WATCHING',
  'ANIME_WATCH_PROGRESS',
  'SAVE_ANIME_WATCH_PROGRESS',
  'POSTS',
  'VIEW_POSTS',
  'UNREAD_NOTIFICATIONS',
  'STORIES',
  'PROFILE',
  'POST_BY_USER',
  'GET_FRIENDS',
  'COMMENTS',
  'CONVERSATIONS',
  'MESSAGES',
  'NOTIFICATIONS',
  'SEARCH',
  'SEND_MESSAGE',
  'SET_LIKE',
]

// k6 кладёт в итоги время по тегу, только если на него есть порог. Порог-пустышка max>=0
// ничего не проверяет, зато даёт разбивку по операциям и страницам для compare.mjs
const ALWAYS = 'max>=0'
for (const op of OPS) options.thresholds[`http_req_duration{op:${op}}`] = [ALWAYS]
for (const name of Object.keys(WEIGHTS)) options.thresholds[`page_duration{page:${name}}`] = [ALWAYS]

const pickPage = () => {
  let roll = Math.random() * TOTAL_WEIGHT
  for (const [name, weight] of Object.entries(WEIGHTS)) {
    roll -= weight
    if (roll < 0) return name
  }
  return 'feed'
}

export function page() {
  const name = pickPage()
  const user = pick(users)
  visit(name, (pageName) => PAGES[name](pageName, user))
}

// ---------- Итоги ----------

const ms = (value) => (value === undefined ? '—' : `${value.toFixed(1)}`)

/** На каком потоке остановился тест точки отказа: линейный рост, поэтому считаем по прошедшему времени. */
const breakpointLine = (data) => {
  const seconds = (data.state?.testRunDurationMs ?? 0) / 1000
  const share = Math.min(seconds / BREAKPOINT.seconds, 1)
  const rate = BREAKPOINT.from + (BREAKPOINT.to - BREAKPOINT.from) * share
  return share >= 1
    ? `Предел не найден: сервер выдержал ${BREAKPOINT.to} страниц/с (поднимите MAX_RATE)`
    : `Предел: ~${Math.round(rate)} страниц/с (остановка на ${seconds.toFixed(0)} с из ${BREAKPOINT.seconds})`
}

export function handleSummary(data) {
  const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19)
  const file = `loadtest/results/${TARGET}-${PROFILE}-${stamp}.json`
  const metric = (name) => data.metrics[name]?.values ?? {}
  const http = metric('http_req_duration')
  const lines = [
    '',
    `AniDale: ${TARGET}, профиль ${PROFILE}, ${BASE_URLS.join(' ')}`,
    `Запросов: ${metric('http_reqs').count ?? 0} (${ms(metric('http_reqs').rate)}/с), страниц: ${metric('iterations').count ?? 0} (${ms(metric('iterations').rate)}/с)`,
    `HTTP-ошибки: ${((metric('http_req_failed').rate ?? 0) * 100).toFixed(2)}%, GraphQL-ошибки: ${((metric('gql_errors').rate ?? 0) * 100).toFixed(2)}%`,
    `Запрос, мс: med ${ms(http.med)}  p95 ${ms(http['p(95)'])}  p99 ${ms(http['p(99)'])}  max ${ms(http.max)}`,
    `Пропущено итераций (сервер не успевал): ${metric('dropped_iterations').count ?? 0}`,
    ...(PROFILE === 'breakpoint' ? [breakpointLine(data)] : []),
    '',
    'Пороги:',
    ...Object.entries(data.metrics)
      .filter(([, value]) => value.thresholds)
      .flatMap(([name, value]) =>
        Object.entries(value.thresholds)
          .filter(([rule]) => rule !== ALWAYS)
          .map(([rule, result]) => `  ${result.ok ? 'ok  ' : 'FAIL'} ${name} ${rule}`),
      ),
    '',
    `Подробно: ${file}`,
    'Время по страницам и операциям: node loadtest/compare.mjs ' + file,
    '',
  ]
  return { stdout: lines.join('\n'), [file]: JSON.stringify(data, null, 2) }
}
