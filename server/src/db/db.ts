import { PrismaClient } from '@prisma/client'

/**
 * Адрес базы с размером пула соединений. По умолчанию Prisma держит «физические ядра × 2 + 1»
 * соединений; под нагрузкой запросы ждут свободное соединение раньше, чем упираются в процессор
 * (это видно в нагрузочном тесте loadtest/). DB_POOL_SIZE задаёт пул явно, если в DB_LINK
 * нет своего connection_limit. Сама PostgreSQL по умолчанию принимает 100 соединений на всех.
 */
export const databaseUrl = (link = process.env.DB_LINK ?? '', poolSize = process.env.DB_POOL_SIZE) => {
  const size = Number(poolSize)
  if (!link || !Number.isInteger(size) || size <= 0 || /[?&]connection_limit=/.test(link)) return link
  return `${link}${link.includes('?') ? '&' : '?'}connection_limit=${size}`
}

const globalForPrisma = global as unknown as { prisma: PrismaClient }

export const prisma = globalForPrisma.prisma || new PrismaClient({ datasourceUrl: databaseUrl() || undefined })

if (process.env.NODE_ENV !== 'production') globalForPrisma.prisma = prisma

export default prisma
