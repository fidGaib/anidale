import { existsSync } from 'node:fs'
import { mkdir, mkdtemp, readdir, rm, writeFile } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import type { VideoInfo } from '@/api/anime/media-probe'
import { av1Args, h264Args, planCompat, TranscodeOptions } from '@/media/encode'
import { TranscodeWorker } from '@/media/transcode-worker'

import { createUser, prisma, resetDb } from './helpers'

const info = (overrides: Partial<VideoInfo> = {}): VideoInfo => ({
  duration: 1440,
  width: 1920,
  height: 1080,
  videoCodec: 'h264',
  audioCodec: 'aac',
  pixelFormat: 'yuv420p',
  bitRate: 3_000_000,
  ...overrides,
})

describe('какой запасной файл нужен', () => {
  it('обычный mp4 с H.264 остаётся как есть, с индексом в конце — перепаковывается', () => {
    expect(planCompat(info(), 'mp4', false)).toBe('reuse')
    expect(planCompat(info(), 'mp4', true)).toBe('faststart')
  })

  it('перекодирует то, что браузеры не играют, и слишком тяжёлый H.264', () => {
    expect(planCompat(info({ videoCodec: 'hevc' }), 'mp4', false)).toBe('encode')
    expect(planCompat(info({ pixelFormat: 'yuv420p10le' }), 'mp4', false)).toBe('encode')
    expect(planCompat(info({ videoCodec: 'vp9' }), 'webm', false)).toBe('encode')
    expect(planCompat(info({ audioCodec: 'flac' }), 'mp4', false)).toBe('encode')
    expect(planCompat(info({ bitRate: 20_000_000 }), 'mp4', false)).toBe('encode')
  })

  it('кодирует AV1 в 10 бит и H.264 в 8 бит, оба с индексом в начале', () => {
    const av1 = av1Args('in.mkv', 'out.mp4')
    expect(av1).toEqual(expect.arrayContaining(['libsvtav1', 'yuv420p10le', '+faststart']))
    expect(av1.at(-1)).toBe('out.mp4')
    const h264 = h264Args('in.mkv', 'out.mp4')
    expect(h264).toEqual(expect.arrayContaining(['libx264', 'yuv420p', '+faststart']))
  })
})

describe('фоновое сжатие', () => {
  let dir: string
  /** Что «закодирует» поддельный ffmpeg: нужен ли новый запасной файл и даст ли AV1 выигрыш. */
  let fake: { compat: boolean; av1: boolean; fail: boolean; during?: () => Promise<void> }

  const transcode = async (_source: string, options: TranscodeOptions) => {
    await fake.during?.()
    if (fake.fail) throw new Error('ffmpeg упал')
    const result = { compat: null as string | null, av1: null as string | null }
    if (fake.compat) {
      result.compat = `${options.outputBase}-h264.mp4`
      await writeFile(result.compat, 'h264')
    }
    if (fake.av1) {
      result.av1 = `${options.outputBase}-av1.mp4`
      await writeFile(result.av1, 'av1')
    }
    return result
  }

  const worker = () => new TranscodeWorker({ storagePath: dir, transcode })

  const put = async (key: string) => {
    await mkdir(path.dirname(path.join(dir, key)), { recursive: true })
    await writeFile(path.join(dir, key), 'source')
  }
  const exists = (key: string) => existsSync(path.join(dir, key))

  const episode = async (video: string) => {
    const release = await prisma.animeRelease.create({
      data: { title: 'Релиз', year: 2026, season: 'Осень', type: 'ТВ', ageRating: '16+', poster: 'anime/posters/x' },
    })
    await put(video)
    return prisma.animeEpisode.create({ data: { releaseId: release.id, number: 1, video } })
  }

  beforeEach(async () => {
    await resetDb()
    dir = await mkdtemp(path.join(os.tmpdir(), 'anidale-transcode-'))
    fake = { compat: false, av1: true, fail: false }
  })

  afterEach(async () => {
    await rm(dir, { recursive: true, force: true })
  })

  it('добавляет серии AV1 и оставляет исходник запасным, если он и так H.264', async () => {
    const saved = await episode('anime/1/1/source-a.mp4')

    expect(await worker().processNext()).toBe(true)

    const done = await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })
    expect(done.transcode).toBe('done')
    expect(done.video).toBe('anime/1/1/source-a.mp4')
    expect(done.videoAv1).toMatch(/^anime\/1\/1\/[0-9a-f-]+-av1\.mp4$/)
    expect(exists(done.videoAv1)).toBe(true)
    expect(await worker().processNext()).toBe(false)
  })

  it('заменяет неподходящий исходник на H.264 и удаляет его', async () => {
    fake.compat = true
    const saved = await episode('anime/1/1/source-a.mp4')

    await worker().processNext()

    const done = await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })
    expect(done.video).toMatch(/-h264\.mp4$/)
    expect(exists(done.video)).toBe(true)
    expect(exists('anime/1/1/source-a.mp4')).toBe(false)
  })

  it('не хранит AV1, если он не меньше запасного файла', async () => {
    fake.av1 = false
    const saved = await episode('anime/1/1/source-a.mp4')

    await worker().processNext()

    const done = await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })
    expect(done).toMatchObject({ transcode: 'done', videoAv1: '', video: 'anime/1/1/source-a.mp4' })
  })

  it('выбрасывает результат, если видео серии заменили во время сжатия', async () => {
    fake.compat = true
    const saved = await episode('anime/1/1/source-a.mp4')
    fake.during = async () => {
      await prisma.animeEpisode.update({
        where: { id: saved.id },
        data: { video: 'anime/1/1/source-b.mp4', transcode: 'pending' },
      })
    }

    await worker().processNext()

    const row = await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })
    expect(row).toMatchObject({ video: 'anime/1/1/source-b.mp4', videoAv1: '', transcode: 'pending' })
    // Результат сжатия старого файла удалён, исходник остался: его уберёт уже сохранение серии
    expect(await readdir(path.join(dir, 'anime/1/1'))).toEqual(['source-a.mp4'])
  })

  it('отмечает ошибку и не повторяет видео по кругу', async () => {
    fake.fail = true
    const saved = await episode('anime/1/1/source-a.mp4')

    expect(await worker().processNext()).toBe(true)
    expect((await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })).transcode).toBe('failed')
    expect(await worker().processNext()).toBe(false)
  })

  it('сжимает общий файл видео один раз и обновляет все записи с ним', async () => {
    fake.compat = true
    const user = await createUser()
    await put('videos/clip.webm')
    const base = { ownerId: user.id, title: 'Ролик', file: 'videos/clip.webm', size: 6, type: 'video/webm' }
    const first = await prisma.video.create({ data: base })
    const copy = await prisma.video.create({ data: base })

    await worker().processNext()

    const rows = await prisma.video.findMany({ where: { id: { in: [first.id, copy.id] } } })
    expect(new Set(rows.map((row) => row.file)).size).toBe(1)
    for (const row of rows) {
      expect(row).toMatchObject({ transcode: 'done', type: 'video/mp4', size: 4 })
      expect(row.file).toMatch(/^videos\/[0-9a-f-]+-h264\.mp4$/)
      expect(row.fileAv1).toMatch(/^videos\/[0-9a-f-]+-av1\.mp4$/)
    }
    expect(exists('videos/clip.webm')).toBe(false)
    expect(await worker().processNext()).toBe(false)
  })

  it('без ffmpeg не запускается и ничего не трогает', async () => {
    const saved = await episode('anime/1/1/source-a.mp4')
    const idle = new TranscodeWorker({ storagePath: dir, transcode, checkEncoders: async () => null })

    expect(await idle.start()).toBe(false)
    idle.nudge()

    expect((await prisma.animeEpisode.findUniqueOrThrow({ where: { id: saved.id } })).transcode).toBe('pending')
  })
})
