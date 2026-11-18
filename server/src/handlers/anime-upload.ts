import { GraphQLError } from 'graphql'
import http from 'http'

import { requireAdmin } from '@/api/anime/access'
import AnimeStorageService, {
  AnimeVideoRejectedError,
  AnimeVideoTooLargeError,
  MAX_ANIME_VIDEO_SIZE,
} from '@/api/anime/anime-storage'
import { storagePath } from '@/config'
import { logger } from '@/utils/logger'

import { parseCookies } from './cookie-parser'

const PATH = '/uploads/anime/video'

const json = (res: http.ServerResponse, status: number, body: unknown) => {
  if (res.headersSent || res.writableEnded) return
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
  })
  res.end(JSON.stringify(body))
}

/** Имя файла приходит в заголовке закодированным: HTTP-заголовки не принимают кириллицу. */
const fileNameFrom = (raw: string | string[] | undefined) => {
  const value = Array.isArray(raw) ? raw[0] : raw
  if (!value) return 'Видео'
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

/**
 * Загрузка серии потоком: тело запроса сразу ложится на диск (в `anime/incoming/`), поэтому файл может быть
 * больше гигабайта и не занимает память процесса. Обычный GraphQL multipart так не умеет —
 * Yoga разбирает форму целиком в память, поэтому для видео нужен отдельный эндпоинт.
 */
export const uploadAnimeVideo = (req: http.IncomingMessage, res: http.ServerResponse): boolean => {
  const url = new URL(req.url ?? '/', 'http://localhost')
  if (url.pathname !== PATH) return false

  if (req.method !== 'POST' && req.method !== 'DELETE') {
    res.setHeader('Allow', 'POST, DELETE')
    json(res, 405, { message: 'Метод не поддерживается' })
    return true
  }

  void handle(req, res, url).catch((error) => {
    if (error instanceof AnimeVideoTooLargeError) {
      json(res, 413, { message: error.message })
      return
    }
    if (error instanceof AnimeVideoRejectedError) {
      json(res, 400, { message: error.message })
      return
    }
    if (error instanceof GraphQLError) {
      json(res, 400, { message: error.message })
      return
    }
    logger.error('Не удалось загрузить видео аниме', error)
    json(res, 500, { message: 'Не удалось загрузить видео' })
  })

  return true
}

const authorize = async (req: http.IncomingMessage, res: http.ServerResponse) => {
  const cookies = parseCookies(req)
  ;(req as http.IncomingMessage & { cookies: Record<string, string> }).cookies = cookies
  try {
    return await requireAdmin(req as http.IncomingMessage & { cookies: Record<string, string> }, res)
  } catch (error) {
    json(res, 403, { message: error instanceof Error ? error.message : 'Нет доступа' })
    return null
  }
}

const handle = async (req: http.IncomingMessage, res: http.ServerResponse, url: URL) => {
  const user = await authorize(req, res)
  if (!user) return

  const storage = new AnimeStorageService(storagePath)

  if (req.method === 'DELETE') {
    // Клиент убирает файл, если серию не удалось сохранить в базе.
    // Удалить так можно только непривязанную загрузку, не готовую серию.
    await storage.discardUpload(url.searchParams.get('file') ?? '')
    res.writeHead(204)
    res.end()
    return
  }

  const declared = Number(req.headers['content-length'] ?? 0)
  if (declared > MAX_ANIME_VIDEO_SIZE) {
    res.setHeader('Connection', 'close')
    json(res, 413, { message: `Видео больше ${MAX_ANIME_VIDEO_SIZE / 1024 / 1024 / 1024} ГБ` })
    return
  }

  const video = await storage.saveVideoStream(req, fileNameFrom(req.headers['x-file-name']))
  json(res, 200, video)
}
