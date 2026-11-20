import { ChildProcess } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { stat } from 'node:fs/promises'
import path from 'node:path'

import AnimeStorageService from '@/api/anime/anime-storage'
import VideoStorageService from '@/api/video/video-service'
import prisma from '@/db/db'
import { logger } from '@/utils/logger'

import { missingEncoders, transcodeFile } from './encode'

/**
 * Фоновое сжатие всех видео в AV1: серий аниме и роликов пользователей.
 *
 * Очереди как отдельной сущности нет: у каждой записи есть поле `transcode`
 * (pending → processing → done | failed). Новая загрузка получает pending по умолчанию,
 * поэтому сжимается сама, и так же один раз дожимаются все старые видео после обновления.
 *
 * Пока видео не сжато, раздаётся исходник: загрузка не ждёт кодирования, которое длится долго.
 * Видео обрабатываются по одному и с пониженным приоритетом процесса.
 */

const POLL_INTERVAL = 60_000

const toKey = (storagePath: string, full: string) => path.relative(storagePath, full).split(path.sep).join('/')

export interface TranscodeWorkerDeps {
  storagePath: string
  transcode?: typeof transcodeFile
  checkEncoders?: typeof missingEncoders
}

export class TranscodeWorker {
  private readonly storagePath: string
  private readonly transcode: typeof transcodeFile
  private readonly checkEncoders: typeof missingEncoders
  private timer: NodeJS.Timeout | null = null
  private running = false
  private enabled = false
  private stopped = false
  private child: ChildProcess | null = null

  constructor(deps: TranscodeWorkerDeps) {
    this.storagePath = deps.storagePath
    this.transcode = deps.transcode ?? transcodeFile
    this.checkEncoders = deps.checkEncoders ?? missingEncoders
  }

  /** Проверяет ffmpeg и запускает обработку. false — сжатие недоступно, видео раздаются как загружены. */
  async start(): Promise<boolean> {
    if (process.env.MEDIA_TRANSCODE?.trim() === 'off') {
      logger.info('Сжатие видео в AV1 выключено (MEDIA_TRANSCODE=off)')
      return false
    }
    const missing = await this.checkEncoders()
    if (missing === null) {
      logger.warn('ffmpeg не найден: видео не сжимаются в AV1. Установите ffmpeg или задайте FFMPEG_PATH')
      return false
    }
    if (missing.length) {
      logger.warn(`В ffmpeg нет кодеров ${missing.join(', ')}: видео не сжимаются в AV1`)
      return false
    }
    // После падения или перезапуска часть видео осталась «в работе» — возвращаем их в очередь.
    // Рассчитано на один экземпляр сервера: два воркера на одной базе начнут одно видео заново.
    await prisma.animeEpisode.updateMany({ where: { transcode: 'processing' }, data: { transcode: 'pending' } })
    await prisma.video.updateMany({ where: { transcode: 'processing' }, data: { transcode: 'pending' } })
    this.enabled = true
    this.stopped = false
    logger.info('Сжатие видео в AV1 включено')
    this.schedule(0)
    return true
  }

  /** Появилось новое видео: проверить очередь сразу, не дожидаясь следующего опроса. */
  nudge() {
    if (this.enabled && !this.stopped && !this.running) this.schedule(0)
  }

  /** Остановка сервера: текущее кодирование прерывается, видео вернётся в очередь при следующем запуске. */
  stop() {
    this.stopped = true
    if (this.timer) clearTimeout(this.timer)
    this.timer = null
    this.child?.kill('SIGKILL')
  }

  private schedule(delay: number) {
    if (this.timer) clearTimeout(this.timer)
    this.timer = setTimeout(() => void this.loop(), delay)
    this.timer.unref?.()
  }

  private async loop() {
    if (this.running || this.stopped) return
    this.running = true
    try {
      while (!this.stopped && (await this.processNext())) {
        // обрабатываем, пока есть очередь
      }
    } catch (error) {
      logger.error('Ошибка очереди сжатия видео', error)
    } finally {
      this.running = false
      if (!this.stopped) this.schedule(POLL_INTERVAL)
    }
  }

  /** Обрабатывает одно видео. false — очередь пуста. Серии идут первыми: их смотрят больше всего. */
  async processNext(): Promise<boolean> {
    return (await this.nextEpisode()) || (await this.nextVideo())
  }

  /** Новые имена рядом с исходником: ключ меняется, поэтому CDN может кэшировать файлы навсегда. */
  private outputBase(key: string) {
    return path.join(this.storagePath, path.dirname(key), randomUUID())
  }

  private async encode(key: string) {
    try {
      const result = await this.transcode(path.join(this.storagePath, key), {
        outputBase: this.outputBase(key),
        onSpawn: (child) => {
          this.child = child
        },
      })
      return {
        compat: result.compat ? toKey(this.storagePath, result.compat) : null,
        av1: result.av1 ? toKey(this.storagePath, result.av1) : null,
      }
    } finally {
      this.child = null
    }
  }

  private async nextEpisode() {
    const episode = await prisma.animeEpisode.findFirst({
      where: { transcode: 'pending', video: { not: '' } },
      orderBy: { id: 'desc' },
      select: { id: true, video: true },
    })
    if (!episode) return false
    const claimed = await prisma.animeEpisode.updateMany({
      where: { id: episode.id, video: episode.video, transcode: 'pending' },
      data: { transcode: 'processing' },
    })
    if (!claimed.count) return true

    const storage = new AnimeStorageService(this.storagePath)
    const where = { id: episode.id, video: episode.video, transcode: 'processing' }
    try {
      const output = await this.encode(episode.video)
      const done = await prisma.animeEpisode.updateMany({
        where,
        data: { video: output.compat ?? episode.video, videoAv1: output.av1 ?? '', transcode: 'done' },
      })
      if (!done.count) {
        // Пока кодировали, серию удалили или заменили видео: результат никому не нужен
        for (const key of [output.compat, output.av1]) if (key) await storage.removeVideo(key)
        return true
      }
      if (output.compat) await storage.removeVideo(episode.video)
      logger.info(`Серия ${episode.id} сжата${output.av1 ? ' в AV1' : ': AV1 не дал выигрыша'}`)
    } catch (error) {
      await this.fail(error, `серию ${episode.id}`, () =>
        prisma.animeEpisode.updateMany({ where, data: { transcode: this.stopped ? 'pending' : 'failed' } }),
      )
    }
    return true
  }

  /**
   * Видео пользователей сжимаются по файлу, а не по записи: один файл может быть прикреплён
   * к нескольким постам копиями записи, и результат получают все они сразу.
   */
  private async nextVideo() {
    const video = await prisma.video.findFirst({
      where: { transcode: 'pending' },
      orderBy: { id: 'desc' },
      select: { file: true },
    })
    if (!video) return false
    const claimed = await prisma.video.updateMany({
      where: { file: video.file, transcode: 'pending' },
      data: { transcode: 'processing' },
    })
    if (!claimed.count) return true

    const storage = new VideoStorageService(this.storagePath)
    try {
      const output = await this.encode(video.file)
      const compatSize = output.compat ? (await stat(path.join(this.storagePath, output.compat))).size : 0
      // Без условия на transcode: копия записи, созданная во время сжатия, тоже получает результат
      const done = await prisma.video.updateMany({
        where: { file: video.file },
        data: {
          fileAv1: output.av1 ?? '',
          transcode: 'done',
          ...(output.compat ? { file: output.compat, size: compatSize, type: 'video/mp4' } : {}),
        },
      })
      if (!done.count) {
        for (const key of [output.compat, output.av1]) if (key) await storage.remove(key)
        return true
      }
      if (output.compat) await storage.remove(video.file)
      logger.info(`Видео ${video.file} сжато${output.av1 ? ' в AV1' : ': AV1 не дал выигрыша'}`)
    } catch (error) {
      await this.fail(error, `видео ${video.file}`, () =>
        prisma.video.updateMany({
          where: { file: video.file, transcode: 'processing' },
          data: { transcode: this.stopped ? 'pending' : 'failed' },
        }),
      )
    }
    return true
  }

  private async fail(error: unknown, what: string, mark: () => Promise<unknown>) {
    if (!this.stopped) logger.error(`Не удалось сжать ${what}`, error)
    await mark().catch((markError) => logger.error('Не удалось отметить ошибку сжатия', markError))
  }
}
