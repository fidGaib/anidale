import { createGraphQLError } from 'graphql-yoga'
import { randomUUID } from 'node:crypto'
import { mkdir, open, rename, rmdir, stat, unlink, writeFile } from 'node:fs/promises'
import path from 'node:path'

import FileStorageService, { SaveImage } from '../post/file-service'
import { MAX_VIDEO_SIZE, detectVideo, videoTitle, videoTitleFromName } from '../video/video-service'
import { VideoInfo, VideoProbeError, faststart, needsFaststart, probeVideo } from './media-probe'

const ANIME_DIR = 'anime'
/** Сюда потоковый эндпоинт кладёт серию до того, как мутация привяжет её к релизу. */
const INCOMING_DIR = `${ANIME_DIR}/incoming`

/** Серия целиком: исходник 1080p спокойно бывает больше гигабайта. */
export const MAX_ANIME_VIDEO_SIZE = 2 * 1024 ** 3

const VIDEO_TYPES: Record<string, string> = {
  mp4: 'video/mp4',
  webm: 'video/webm',
  ogv: 'video/ogg',
}

export interface AnimeVideo {
  /** Ключ в хранилище, например `anime/16/3/source-1a2b3c4d.mp4`. */
  file: string
  size: number
  type: string
  title: string
  /** Длительность в секундах по ffprobe; 0 — неизвестна. */
  duration: number
}

/** К какой серии привязывается видео: от этого зависит его ключ. */
export interface EpisodeTarget {
  releaseId: number
  number: number
}

/**
 * Ключ серии в хранилище. Раскладка та же, что будет в S3:
 *   anime/<releaseId>/<серия>/source-<id>.mp4   — исходник
 *   anime/<releaseId>/<серия>/<id>/720p/…       — HLS, появится позже
 * Суффикс делает ключ неизменяемым: замена серии даёт новый адрес, поэтому файл можно
 * кэшировать в CDN навсегда (immutable) и не думать о сбросе кэша.
 */
export const episodeVideoKey = (target: EpisodeTarget, ext: string) =>
  `${ANIME_DIR}/${target.releaseId}/${target.number}/source-${randomUUID().slice(0, 8)}.${ext}`

/** Файл не влез в лимит: обработчик загрузки отвечает на это кодом 413. */
export class AnimeVideoTooLargeError extends Error {}

/** Содержимое не похоже на видео: обработчик отвечает кодом 400. */
export class AnimeVideoRejectedError extends Error {}

export type AnimeImage = SaveImage

const tooLarge = () => `Видео больше ${MAX_ANIME_VIDEO_SIZE / 1024 / 1024 / 1024} ГБ`

/** Путь внутри каталога `dir` хранилища или null, если он ведёт наружу. */
const inside = (storagePath: string, dir: string, relative: string) => {
  const clean = relative.trim()
  if (!clean.startsWith(`${dir}/`)) return null
  const root = path.resolve(storagePath, dir)
  const full = path.resolve(storagePath, clean)
  return full.startsWith(root + path.sep) ? { clean, full } : null
}

/**
 * Файлы каталога аниме лежат в `anime/` и открыты всем: каталог публичный, поэтому
 * постеры, кадры и серии не проходят проверку «виден ли объект» из storage/access.ts
 * (кроме `anime/incoming/` — там ещё не привязанные загрузки). Пишет сюда только администратор.
 */
class AnimeStorageService {
  private images: FileStorageService

  constructor(private storagePath: string) {
    this.images = new FileStorageService(storagePath)
  }

  /** Постер или кадр серии: картинка проверяется и перекодируется в webp (как фото постов). */
  async saveImage(file: File, kind: 'posters' | 'previews'): Promise<AnimeImage> {
    if (!file) throw createGraphQLError('Выберите изображение')
    return await this.images.saveImage(file, `${ANIME_DIR}/${kind}/`)
  }

  /**
   * Проверка ffprobe и faststart для файла, который уже лежит на диске.
   * Без ffmpeg в системе шаг пропускается (см. media-probe.ts).
   */
  private async prepare(full: string, ext: string): Promise<VideoInfo | null> {
    try {
      const info = await probeVideo(full)
      if (ext === 'mp4' && (await needsFaststart(full))) {
        const temp = path.join(path.dirname(full), `.faststart-${randomUUID()}.mp4`)
        try {
          if (await faststart(full, temp)) await rename(temp, full)
        } finally {
          await unlink(temp).catch(() => undefined)
        }
      }
      return info
    } catch (error) {
      if (error instanceof VideoProbeError) throw new AnimeVideoRejectedError(error.message)
      throw error
    }
  }

  /** Перекладывает проверенный файл на постоянный ключ серии. */
  private async place(full: string, target: EpisodeTarget, ext: string) {
    const key = episodeVideoKey(target, ext)
    const destination = path.join(this.storagePath, key)
    await mkdir(path.dirname(destination), { recursive: true })
    await rename(full, destination)
    return key
  }

  /** Видео серии из GraphQL (до 100 МБ): формат определяется по содержимому, расширение выбирает сервер. */
  async saveVideo(file: File, target: EpisodeTarget): Promise<AnimeVideo> {
    if (!file) throw createGraphQLError('Выберите видеофайл')
    if (file.size > MAX_VIDEO_SIZE) {
      throw createGraphQLError(`Размер видео больше ${MAX_VIDEO_SIZE / 1024 / 1024} МБ`)
    }
    const buffer = Buffer.from(await file.arrayBuffer())
    const format = detectVideo(buffer)
    if (!format) throw createGraphQLError('Можно загружать только видео (mp4, webm, ogv)')

    const dir = path.join(this.storagePath, INCOMING_DIR)
    await mkdir(dir, { recursive: true })
    const temp = path.join(dir, `.upload-${randomUUID()}`)
    await writeFile(temp, buffer, { flag: 'wx' })
    try {
      const info = await this.prepare(temp, format.ext).catch((error) => {
        if (error instanceof AnimeVideoRejectedError) throw createGraphQLError(error.message)
        throw error
      })
      const size = (await stat(temp)).size
      const key = await this.place(temp, target, format.ext)
      return { file: key, size, type: format.type, title: videoTitle(file), duration: info?.duration ?? 0 }
    } finally {
      await unlink(temp).catch(() => undefined)
    }
  }

  /**
   * Большие серии: поток сразу пишется на диск, без буфера в памяти.
   * Сначала во временный файл — недокачанный кусок не должен выглядеть как рабочая серия.
   * Проверка и faststart делаются здесь, а не в мутации: у этого запроса таймаут в час,
   * а GraphQL за nginx ждёт ответа около минуты.
   */
  async saveVideoStream(source: AsyncIterable<Uint8Array>, fileName: string): Promise<AnimeVideo> {
    const dir = path.join(this.storagePath, INCOMING_DIR)
    await mkdir(dir, { recursive: true })

    const temp = path.join(dir, `.upload-${randomUUID()}`)
    const handle = await open(temp, 'wx')
    let size = 0
    let head = Buffer.alloc(0)
    let format: ReturnType<typeof detectVideo> = null

    try {
      for await (const chunk of source) {
        const buffer = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
        size += buffer.length
        if (size > MAX_ANIME_VIDEO_SIZE) throw new AnimeVideoTooLargeError(tooLarge())
        // Формат определяется по первым байтам; дальше содержимое уже не смотрим
        if (!format) {
          head = Buffer.concat([head, buffer.subarray(0, Math.max(0, 12 - head.length))])
          if (head.length >= 12) format = detectVideo(head)
        }
        await handle.write(buffer)
      }
      await handle.close()

      format ??= detectVideo(head)
      if (size === 0) throw new AnimeVideoRejectedError('Файл пустой')
      if (!format) throw new AnimeVideoRejectedError('Можно загружать только видео (mp4, webm, ogv)')

      const info = await this.prepare(temp, format.ext)
      const relative = `${INCOMING_DIR}/${randomUUID()}.${format.ext}`
      await rename(temp, path.join(this.storagePath, relative))
      const saved = await stat(path.join(this.storagePath, relative))
      return {
        file: relative,
        size: saved.size,
        type: format.type,
        title: videoTitleFromName(fileName),
        duration: info?.duration ?? 0,
      }
    } catch (error) {
      await handle.close().catch(() => undefined)
      await unlink(temp).catch(() => undefined)
      throw error
    }
  }

  /**
   * Привязывает к серии файл, который загрузил потоковый эндпоинт: проверяет, что он лежит
   * в `anime/incoming/`, и переносит на ключ серии. Так мутация не может сослаться
   * на произвольный файл, в том числе на видео другой серии.
   */
  async acceptVideo(relative: string, target: EpisodeTarget): Promise<AnimeVideo> {
    const notFound = () => createGraphQLError('Видео не найдено. Загрузите файл заново')
    const found = inside(this.storagePath, INCOMING_DIR, relative)
    const ext = path.extname(relative.trim()).slice(1).toLowerCase()
    const type = VIDEO_TYPES[ext]
    if (!found || !type || path.basename(found.full).startsWith('.')) throw notFound()

    const stats = await stat(found.full).catch(() => null)
    if (!stats?.isFile() || stats.size === 0) throw notFound()

    // Файл уже проверен при загрузке; ffprobe здесь быстрый (moov в начале) и нужен ради длительности
    const info = await probeVideo(found.full).catch(() => null)
    const key = await this.place(found.full, target, ext)
    return {
      file: key,
      size: stats.size,
      type,
      title: videoTitleFromName(path.basename(found.clean)),
      duration: info?.duration ?? 0,
    }
  }

  async removeImage(image: Partial<SaveImage> | string) {
    try {
      await this.images.removeFiles(image)
    } catch (error) {
      console.error('Не удалось удалить изображение аниме', error)
    }
  }

  /** Убирает загрузку, которую так и не привязали к серии (клиент не смог сохранить серию). */
  async discardUpload(relative: string) {
    const found = inside(this.storagePath, INCOMING_DIR, relative)
    if (!found) return
    await unlink(found.full).catch((error: NodeJS.ErrnoException) => {
      if (error.code !== 'ENOENT') console.error('Не удалось удалить загрузку', relative, error)
    })
  }

  /**
   * Удаляет видео серии. Принимает только видеофайлы внутри `anime/`, чтобы нельзя было
   * выйти из каталога или стереть постер. Опустевшие папки серии и релиза тоже убираются.
   */
  async removeVideo(relative: string) {
    if (!relative) return
    const found = inside(this.storagePath, ANIME_DIR, relative)
    if (!found || !VIDEO_TYPES[path.extname(found.full).slice(1).toLowerCase()]) return
    try {
      await unlink(found.full)
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== 'ENOENT') {
        console.error('Не удалось удалить видео аниме', relative, error)
        return
      }
    }
    const root = path.resolve(this.storagePath, ANIME_DIR)
    let dir = path.dirname(found.full)
    while (dir.startsWith(root + path.sep)) {
      try {
        await rmdir(dir)
      } catch {
        break // в папке ещё что-то есть
      }
      dir = path.dirname(dir)
    }
  }
}

export default AnimeStorageService
