/**
 * Тестовые данные для нагрузочных тестов: пользователи с готовыми сессиями, подписки, посты,
 * лайки, комментарии, диалоги, уведомления и каталог аниме.
 *
 * Запуск (из папки server, база — из server/.env):
 *   npx vite-node ../loadtest/seed.ts
 *   LOADTEST_USERS=2000 npx vite-node ../loadtest/seed.ts   # больше данных
 *
 * Повторный запуск сначала удаляет прошлые тестовые данные: пользователей `lt_*`
 * и релизы с пометкой [LT]. Остальное в базе не трогается.
 *
 * Пишет loadtest/fixtures.json: id пользователей, их refresh-токены и id контента.
 * Токены настоящие (подписаны JWT_REFRESH_SECRET из .env), поэтому файл в git не попадает.
 * Go-сервер на той же базе и с тем же секретом примет те же токены.
 */
import { writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import passwordService from '@/api/user/password-service'
import tokenService from '@/api/user/token-service'
import prisma from '@/db/db'

const USERS = Math.max(50, Number(process.env.LOADTEST_USERS) || 1000)
const FOLLOWS_PER_USER = 30
const POSTS_PER_USER = 20
const LIKES_PER_USER = 50
const COMMENTS_PER_USER = 10
const PEERS_PER_USER = 5
const MESSAGES_PER_DIALOG = 40
const NOTIFICATIONS_PER_USER = 20
const RELEASES = 100
const EPISODES_PER_RELEASE = 12
const GENRES = 20

const LOGIN_PREFIX = 'lt_'
const RELEASE_MARK = '[LT]'

// Детерминированный генератор: одинаковые данные от запуска к запуску, честное сравнение
let seed = 42
const random = () => {
  seed = (seed * 1_103_515_245 + 12_345) % 2_147_483_648
  return seed / 2_147_483_648
}
const pick = <T>(list: T[]) => list[Math.floor(random() * list.length)]
const sample = <T>(list: T[], count: number) => {
  const copy = [...list]
  for (let i = copy.length - 1; i > 0; i--) {
    const j = Math.floor(random() * (i + 1))
    ;[copy[i], copy[j]] = [copy[j], copy[i]]
  }
  return copy.slice(0, count)
}

const WORDS =
  'аниме серия сезон озвучка сюжет герой финал опенинг эндинг студия персонаж арка манга рисовка музыка эпизод релиз смотреть ждать советую'.split(
    ' ',
  )
const sentence = (min: number, max: number) => {
  const length = min + Math.floor(random() * (max - min + 1))
  const words = Array.from({ length }, () => pick(WORDS))
  return words.join(' ').replace(/^./, (letter) => letter.toUpperCase()) + '.'
}

/** createMany пачками: один огромный INSERT упирается в лимит параметров PostgreSQL. */
const inChunks = async <T>(rows: T[], insert: (chunk: T[]) => Promise<unknown>, size = 5000) => {
  for (let i = 0; i < rows.length; i += size) await insert(rows.slice(i, i + size))
}

const step = (label: string) => {
  const started = Date.now()
  return () => console.log(`  ${label}: ${((Date.now() - started) / 1000).toFixed(1)} с`)
}

const cleanup = async () => {
  const done = step('удаление прошлых тестовых данных')
  const users = (await prisma.user.findMany({ where: { login: { startsWith: LOGIN_PREFIX } }, select: { id: true } })).map(
    (user) => user.id,
  )
  if (users.length) {
    // У сообщений и диалогов нет каскадного удаления от пользователя
    const conversations = { OR: [{ userAId: { in: users } }, { userBId: { in: users } }] }
    await prisma.message.deleteMany({ where: { conversation: conversations } })
    await prisma.conversation.deleteMany({ where: conversations })
    await prisma.message.deleteMany({ where: { senderId: { in: users } } })
    await prisma.like.deleteMany({ where: { userId: { in: users } } })
    await prisma.comment.deleteMany({ where: { userId: { in: users } } })
    await prisma.animeWatchProgress.deleteMany({ where: { userId: { in: users } } })
    // Картинки постов и музыка тоже держат пользователя без каскада (их добавляют нагрузочные прогоны)
    await prisma.postImage.deleteMany({ where: { post: { owner: { in: users } } } })
    await prisma.music.deleteMany({ where: { owner: { in: users } } })
    await prisma.post.deleteMany({ where: { owner: { in: users } } })
    await prisma.user.deleteMany({ where: { id: { in: users } } })
  }
  await prisma.animeRelease.deleteMany({ where: { title: { startsWith: RELEASE_MARK } } })
  await prisma.animeGenre.deleteMany({ where: { name: { startsWith: 'LT ' }, releases: { none: {} } } })
  done()
}

// --clean: только удалить тестовые данные, ничего не засевая заново
const clean = async () => {
  const lt = { login: { startsWith: LOGIN_PREFIX } }
  const counts = {
    'пользователи lt_*': await prisma.user.count({ where: lt }),
    'их посты': await prisma.post.count({ where: { user: lt } }),
    'релизы [LT]': await prisma.animeRelease.count({ where: { title: { startsWith: RELEASE_MARK } } }),
    'жанры LT': await prisma.animeGenre.count({ where: { name: { startsWith: 'LT ' } } }),
    'остальные пользователи': await prisma.user.count({ where: { NOT: lt } }),
    'остальные релизы': await prisma.animeRelease.count({ where: { NOT: { title: { startsWith: RELEASE_MARK } } } }),
  }
  console.table(counts)
  if (process.argv.includes('--dry-run')) return
  await cleanup()
  console.log('Тестовые данные удалены, остальное не тронуто')
}

const main = async () => {
  if (process.argv.includes('--clean')) return clean()
  console.log(`Тестовые данные: ${USERS} пользователей`)
  await cleanup()

  let done = step('пользователи и сессии')
  // Через passwordService: Argon2id с PASS_PEPPER из .env, как у настоящих пользователей,
  // поэтому под тестовыми аккаунтами можно войти и через сайт
  const pass = await passwordService.hash('loadtest-password')
  await inChunks(
    Array.from({ length: USERS }, (_, i) => {
      const login = `${LOGIN_PREFIX}${String(i + 1).padStart(5, '0')}`
      return { login, email: `${login}@loadtest.invalid`, pass, avatar: '', isActivated: true, status: sentence(2, 5) }
    }),
    (chunk) => prisma.user.createMany({ data: chunk }),
  )
  const users = await prisma.user.findMany({
    where: { login: { startsWith: LOGIN_PREFIX } },
    orderBy: { id: 'asc' },
    select: { id: true, login: true, avatar: true },
  })
  const ids = users.map((user) => user.id)
  const sessions = await Promise.all(
    users.map(async (user) => ({ id: user.id, token: (await tokenService.generateTokens(user)).refreshToken })),
  )
  await inChunks(sessions, (chunk) =>
    prisma.token.createMany({ data: chunk.map((session) => ({ userId: session.id, refreshToken: session.token })) }),
  )
  done()

  done = step('подписки')
  const follows = ids.flatMap((id) =>
    sample(
      ids.filter((other) => other !== id),
      FOLLOWS_PER_USER,
    ).map((other) => ({ followerId: id, followingId: other })),
  )
  await inChunks(follows, (chunk) => prisma.subscription.createMany({ data: chunk, skipDuplicates: true }))
  done()

  done = step('посты')
  const now = Date.now()
  await inChunks(
    ids.flatMap((id) =>
      Array.from({ length: POSTS_PER_USER }, () => ({
        owner: id,
        description: sentence(5, 40),
        date: new Date(now - Math.floor(random() * 60 * 86_400_000)),
        views: Math.floor(random() * 500),
      })),
    ),
    (chunk) => prisma.post.createMany({ data: chunk }),
  )
  const postIds = (
    await prisma.post.findMany({ where: { owner: { in: ids } }, select: { id: true }, orderBy: { id: 'asc' } })
  ).map((post) => post.id)
  done()

  done = step('лайки и комментарии')
  await inChunks(
    ids.flatMap((id) => sample(postIds, LIKES_PER_USER).map((postId) => ({ userId: id, postId }))),
    (chunk) => prisma.like.createMany({ data: chunk, skipDuplicates: true }),
  )
  await inChunks(
    ids.flatMap((id) => Array.from({ length: COMMENTS_PER_USER }, () => ({ userId: id, postId: pick(postIds), text: sentence(3, 15) }))),
    (chunk) => prisma.comment.createMany({ data: chunk }),
  )
  done()

  done = step('диалоги и сообщения')
  const pairs = new Map<string, [number, number]>()
  for (const id of ids) {
    for (const other of sample(
      ids.filter((x) => x !== id),
      PEERS_PER_USER,
    )) {
      const pair: [number, number] = id < other ? [id, other] : [other, id]
      pairs.set(pair.join(':'), pair)
    }
  }
  await inChunks([...pairs.values()], (chunk) =>
    prisma.conversation.createMany({ data: chunk.map(([userAId, userBId]) => ({ userAId, userBId })) }),
  )
  const conversations = await prisma.conversation.findMany({
    where: { userAId: { in: ids } },
    select: { id: true, userAId: true, userBId: true },
  })
  await inChunks(
    conversations.flatMap((conversation) =>
      Array.from({ length: MESSAGES_PER_DIALOG }, (_, i) => ({
        conversationId: conversation.id,
        senderId: random() < 0.5 ? conversation.userAId : conversation.userBId,
        text: sentence(1, 20),
        date: new Date(now - (MESSAGES_PER_DIALOG - i) * 600_000),
      })),
    ),
    (chunk) => prisma.message.createMany({ data: chunk }),
  )
  // Последнее сообщение и время диалога — как после настоящей переписки
  await prisma.$executeRaw`
    UPDATE "Conversation" c SET "lastMessageId" = m.max_id, "lastMessageAt" = m.max_date
    FROM (SELECT "conversationId", MAX(id) AS max_id, MAX(date) AS max_date FROM "Message" GROUP BY "conversationId") m
    WHERE m."conversationId" = c.id AND c."userAId" = ANY(${ids})`
  done()

  done = step('уведомления')
  await inChunks(
    ids.flatMap((id) =>
      Array.from({ length: NOTIFICATIONS_PER_USER }, () => ({
        userId: id,
        actorId: pick(ids),
        type: 'like',
        postId: pick(postIds),
        readAt: random() < 0.6 ? new Date() : null,
      })),
    ),
    (chunk) => prisma.notification.createMany({ data: chunk }),
  )
  done()

  done = step('каталог аниме')
  // Постер берём у существующего релиза, чтобы картинки на страницах не были битыми
  const poster = (await prisma.animeRelease.findFirst({ where: { poster: { not: '' } }, select: { poster: true } }))?.poster ?? ''
  const genres = await Promise.all(
    Array.from({ length: GENRES }, (_, i) =>
      prisma.animeGenre.upsert({ where: { name: `LT Жанр ${i + 1}` }, create: { name: `LT Жанр ${i + 1}` }, update: {} }),
    ),
  )
  const seasons = ['Зима', 'Весна', 'Лето', 'Осень']
  const releaseIds: number[] = []
  const episodes: Record<number, number[]> = {}
  for (let i = 0; i < RELEASES; i++) {
    const release = await prisma.animeRelease.create({
      data: {
        title: `${RELEASE_MARK} ${sentence(1, 4).slice(0, -1)} ${i + 1}`,
        originalTitle: `Loadtest ${i + 1}`,
        description: sentence(20, 60),
        year: 2000 + Math.floor(random() * 27),
        season: pick(seasons),
        type: pick(['ТВ', 'ONA', 'OVA', 'Фильм']),
        ageRating: pick(['12+', '16+', '18+']),
        status: pick(['ongoing', 'completed', 'announced']),
        poster,
        franchise: i % 10 === 0 ? `${RELEASE_MARK} Франшиза ${i / 10 + 1}` : '',
        genres: { connect: sample(genres, 3).map((genre) => ({ id: genre.id })) },
      },
    })
    releaseIds.push(release.id)
    // Видео не указываем: файлы тестам не нужны, а сжатие в AV1 пропускает серии без видео
    await prisma.animeEpisode.createMany({
      data: Array.from({ length: EPISODES_PER_RELEASE }, (_, n) => ({
        releaseId: release.id,
        number: n + 1,
        title: sentence(2, 5),
        duration: '24:00',
        publishedAt: new Date(now - (EPISODES_PER_RELEASE - n) * 7 * 86_400_000 - i * 3_600_000),
      })),
    })
    episodes[release.id] = (
      await prisma.animeEpisode.findMany({ where: { releaseId: release.id }, select: { id: true }, orderBy: { number: 'asc' } })
    ).map((episode) => episode.id)
    if (i % 4 === 0) {
      await prisma.animeScheduleEntry.create({
        data: {
          releaseId: release.id,
          episodeNumber: EPISODES_PER_RELEASE + 1,
          airAt: new Date(now + (Math.floor(random() * 3) - 1) * 86_400_000),
        },
      })
    }
  }
  // Прогресс просмотра: блок «Продолжить просмотр» у вошедших
  await inChunks(
    ids.flatMap((id) =>
      sample(releaseIds, 5).map((releaseId) => ({
        userId: id,
        releaseId,
        episodeId: pick(episodes[releaseId]),
        position: Math.floor(random() * 1400),
        duration: 1440,
      })),
    ),
    (chunk) => prisma.animeWatchProgress.createMany({ data: chunk, skipDuplicates: true }),
  )
  done()

  const peers: Record<number, number[]> = {}
  for (const [a, b] of pairs.values()) {
    ;(peers[a] ??= []).push(b)
    ;(peers[b] ??= []).push(a)
  }
  const fixtures = {
    createdAt: new Date().toISOString(),
    users: sessions.map((session) => ({ ...session, peers: peers[session.id] ?? [] })),
    postIds: sample(postIds, 2000),
    releaseIds,
    episodes,
    genreIds: genres.map((genre) => genre.id),
  }
  const out = path.join(path.dirname(fileURLToPath(import.meta.url)), 'fixtures.json')
  writeFileSync(out, JSON.stringify(fixtures))
  console.log(
    `Готово: ${ids.length} пользователей, ${postIds.length} постов, ${conversations.length} диалогов, ${releaseIds.length} релизов → ${out}`,
  )
}

await main()
await prisma.$disconnect()
process.exit(0)
