#!/usr/bin/env node
/**
 * Убирает видео серий, на которые не ссылается база: остаются после неудачной загрузки
 * или закрытой вкладки. Свежие файлы не трогает — мутация могла ещё не дойти.
 *
 * Запуск (из папки server):
 *   npm run storage:prune            # только показать, что будет удалено
 *   npm run storage:prune -- --apply # удалить
 *
 * Настройки:
 *   STORAGE_DIR   — каталог хранилища (по умолчанию server/storage)
 *   PRUNE_HOURS   — возраст файла в часах, после которого его можно удалять (по умолчанию 24)
 */
import 'dotenv/config'
import { existsSync } from 'node:fs'
import { readdir, rmdir, stat, unlink } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { PrismaClient } from '@prisma/client'

const serverRoot = path.resolve(fileURLToPath(new URL('..', import.meta.url)))
const storageDir = path.resolve(serverRoot, process.env.STORAGE_DIR?.trim() || 'storage')
const animeDir = path.join(storageDir, 'anime')
const maxAgeHours = Math.max(1, Number(process.env.PRUNE_HOURS || 24))
const apply = process.argv.includes('--apply')

// Видео лежат в anime/<releaseId>/<серия>/, загрузки до привязки — в anime/incoming/,
// старые серии — в anime/videos/. Постеры и кадры (webp) не трогаем.
const VIDEO_EXT = new Set(['.mp4', '.webm', '.ogv'])
const SKIP_DIRS = new Set(['posters', 'previews'])

if (!existsSync(animeDir)) {
  console.log(`Каталог аниме не найден: ${animeDir}`)
  process.exit(0)
}

const prisma = new PrismaClient()
const used = new Set(
  (
    await prisma.animeEpisode.findMany({
      where: { video: { not: '' } },
      select: { video: true, videoAv1: true },
    })
  ).flatMap((episode) => [episode.video, episode.videoAv1].filter(Boolean)),
)
await prisma.$disconnect()

/** Все видео и брошенные временные файлы (.upload-*, .faststart-*, .transcode-*) внутри anime/. */
const walk = async function* (dir, relative) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    const rel = relative ? `${relative}/${entry.name}` : entry.name
    if (entry.isDirectory()) {
      if (!relative && SKIP_DIRS.has(entry.name)) continue
      yield* walk(full, rel)
    } else if (entry.isFile()) {
      const temp = ['.upload-', '.faststart-', '.transcode-'].some((prefix) => entry.name.startsWith(prefix))
      if (temp || VIDEO_EXT.has(path.extname(entry.name).toLowerCase())) yield { full, relative: `anime/${rel}` }
    }
  }
}

const now = Date.now()
const orphans = []
for await (const file of walk(animeDir, '')) {
  if (used.has(file.relative)) continue
  const stats = await stat(file.full).catch(() => null)
  if (!stats) continue
  const ageHours = (now - stats.mtimeMs) / 36e5
  if (ageHours < maxAgeHours) continue
  orphans.push({ ...file, size: stats.size, ageHours })
}

/** Убирает опустевшие папки серий и релизов (сама anime/ остаётся). */
const removeEmptyDirs = async (dir) => {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) await removeEmptyDirs(path.join(dir, entry.name))
  }
  if (dir !== animeDir && (await readdir(dir)).length === 0) await rmdir(dir).catch(() => undefined)
}

const mb = (bytes) => `${(bytes / 1024 / 1024).toFixed(1)} МБ`
for (const file of orphans) {
  console.log(`${file.relative}  ${mb(file.size)}  ${Math.floor(file.ageHours)} ч`)
  if (apply) await unlink(file.full).catch(() => undefined)
}
if (apply) await removeEmptyDirs(animeDir)

const total = orphans.reduce((sum, file) => sum + file.size, 0)
console.log('-'.repeat(24))
console.log(
  apply
    ? `Удалено файлов: ${orphans.length}, освобождено ${mb(total)}`
    : `Осиротевших файлов: ${orphans.length}, ${mb(total)}. Для удаления повторите с --apply`,
)
