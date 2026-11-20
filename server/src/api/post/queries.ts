import { Prisma } from '@prisma/client'

import prisma from '@/db/db'

/**
 * Запросы к постам, которые Prisma строит неэффективно; здесь они написаны на SQL.
 * Найдены нагрузочным тестом (loadtest/): именно они упирали в процессор PostgreSQL.
 */

export type PostCounts = { likes: number; comments: number; reposts: number }

/**
 * Счётчики лайков, комментариев и репостов для страницы постов.
 * `_count` у Prisma присоединяет GROUP BY по всей таблице лайков и комментариев без условия,
 * и PostgreSQL ради 15 постов перебирает все лайки сайта. Здесь каждый счётчик — поиск по индексу.
 */
export const postCounts = async (ids: number[]) => {
  const counts = new Map<number, PostCounts>()
  if (ids.length === 0) return counts
  const rows = await prisma.$queryRaw<({ id: number } & PostCounts)[]>`
    SELECT p.id,
      (SELECT count(*) FROM "Like" l WHERE l."postId" = p.id)::int AS likes,
      (SELECT count(*) FROM "Comment" c WHERE c."postId" = p.id)::int AS comments,
      (SELECT count(*) FROM "Post" r WHERE r."repostOfId" = p.id)::int AS reposts
    FROM unnest(${[...new Set(ids)]}::int[]) AS p(id)`
  for (const { id, ...row } of rows) counts.set(id, row)
  return counts
}

/**
 * Шаблон LIKE «содержит text» — ровно такой, какой строил `contains` Prisma: текст не экранируется,
 * поэтому % и _ в запросе работают как подстановочные знаки (так было и раньше).
 */
const containsPattern = (text: string) => `%${text}%`

let fastCollation: Promise<Prisma.Sql> | undefined

/**
 * Правило сравнения для lower() в поиске. Встроенное pg_c_utf8 (PostgreSQL 17+) переводит в нижний регистр
 * по таблицам Unicode, не спрашивая локаль ОС: с локалью Windows это втрое быстрее (90 → 30 мс на 20 000 постов).
 * На PostgreSQL 16 (CI, Ubuntu 24.04) его нет — тогда обычный lower(), как у ILIKE.
 */
const searchCollation = () =>
  (fastCollation ??= prisma.$queryRaw<{ found: boolean }[]>`
      SELECT EXISTS (SELECT 1 FROM pg_collation WHERE collname = 'pg_c_utf8') AS found`
    .then(([row]) => (row?.found ? Prisma.raw(' COLLATE pg_c_utf8') : Prisma.empty))
    .catch((error) => {
      fastCollation = undefined
      throw error
    }))

/**
 * Текст поста содержит search без учёта регистра: lower() строки и шаблона, как делает ILIKE
 * в многобайтовой кодировке. Сам перевод в нижний регистр и есть основная работа поиска.
 */
export const descriptionContains = async (search: string) => {
  const collate = await searchCollation()
  return Prisma.sql`lower(p."description"${collate}) LIKE lower(${containsPattern(search)}${collate})`
}

/** Записи, которые не показываются в общей ленте и поиске: предложенные и записи закрытых сообществ. */
const publicOnly = Prisma.sql`NOT p."suggested" AND (p."communityId" IS NULL OR c."isClosed" = false)`

/** Сколько постов находит общий поиск (как раньше: архивные считаются, предложенные и закрытые — нет). */
export const countSearchPosts = async (search: string) => {
  const [row] = await prisma.$queryRaw<{ total: number }[]>`
    SELECT count(*)::int AS total
    FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
    WHERE ${await descriptionContains(search)} AND ${publicOnly}`
  return row?.total ?? 0
}

/**
 * id страницы постов с текстовым поиском, в нужном порядке. Условия те же, что у PostService.find:
 * на стене человека (userId) — его записи без записей от имени сообществ, закреплённая первой;
 * в общей ленте — без закрытых сообществ.
 */
export const searchPostIds = async (input: {
  search: string
  userId?: number
  archived: boolean
  ownOnly: boolean
  take: number
  skip: number
}) => {
  const where = [
    await descriptionContains(input.search),
    Prisma.sql`p."archived" = ${input.archived}`,
    input.userId
      ? Prisma.sql`p."owner" = ${input.userId} AND p."communityId" IS NULL AND NOT p."suggested"`
      : publicOnly,
    ...(input.ownOnly ? [Prisma.sql`p."repostOfId" IS NULL`] : []),
  ]
  const order = input.userId ? Prisma.sql`p."pinned" DESC, p.id DESC` : Prisma.sql`p.id DESC`
  const rows = await prisma.$queryRaw<{ id: number }[]>`
    SELECT p.id FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
    WHERE ${Prisma.join(where, ' AND ')}
    ORDER BY ${order}
    LIMIT ${input.take} OFFSET ${input.skip}`
  return rows.map((row) => row.id)
}

/**
 * Засчитывает просмотры одним запросом: новые записи PostView и рост счётчиков только у них.
 * Раньше на каждый пост открывалась своя транзакция, и под нагрузкой они ждали свободное соединение.
 * Строки постов блокируются по возрастанию id, чтобы параллельные запросы не ловили взаимную блокировку.
 */
export const countViews = async (userId: number, postIds: number[]) => {
  const ids = [...new Set(postIds)].sort((a, b) => a - b)
  if (ids.length === 0) return
  await prisma.$executeRaw`
    WITH fresh AS (
      INSERT INTO "PostView" ("postId", "userId")
      SELECT id, ${userId} FROM unnest(${ids}::int[]) AS v(id) ORDER BY id
      ON CONFLICT DO NOTHING
      RETURNING "postId"
    ), locked AS (
      SELECT id FROM "Post" WHERE id IN (SELECT "postId" FROM fresh) ORDER BY id FOR UPDATE
    )
    UPDATE "Post" SET "views" = "views" + 1 WHERE id IN (SELECT id FROM locked)`
}
