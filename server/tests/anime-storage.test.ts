import { mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const probe = vi.hoisted(() => ({ reject: false, duration: 1440 }))

// Фикстуры — не настоящее видео, поэтому ffprobe/ffmpeg подменяются; сами они проверяются в media-probe.test.ts
vi.mock('@/api/anime/media-probe', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/anime/media-probe')>()
  return {
    ...actual,
    probeVideo: vi.fn(async () => {
      if (probe.reject) throw new actual.VideoProbeError('Файл повреждён или это не видео')
      return { duration: probe.duration, width: 1920, height: 1080, videoCodec: 'h264', audioCodec: 'aac' }
    }),
    needsFaststart: vi.fn(async () => false),
    faststart: vi.fn(async () => true),
  }
})

const { default: AnimeStorageService } = await import('@/api/anime/anime-storage')

/** Небольшой «mp4»: сигнатуры достаточно, содержимое дальше не проверяется. */
const mp4 = (size = 64) => {
  const buf = Buffer.alloc(size)
  buf.write('ftypisom', 4, 'latin1')
  return buf
}

const stream = async function* (...chunks: Buffer[]) {
  for (const chunk of chunks) yield chunk
}

const target = { releaseId: 16, number: 3 }

let dir: string
let storage: InstanceType<typeof AnimeStorageService>

beforeEach(async () => {
  dir = await mkdtemp(path.join(os.tmpdir(), 'anidale-anime-'))
  storage = new AnimeStorageService(dir)
  probe.reject = false
  probe.duration = 1440
})

afterEach(async () => {
  await rm(dir, { recursive: true, force: true })
})

describe('потоковая загрузка видео аниме', () => {
  it('пишет файл в anime/incoming и определяет формат по первым байтам', async () => {
    const saved = await storage.saveVideoStream(stream(mp4(64), Buffer.alloc(100)), 'Серия 1.mp4')

    expect(saved.file).toMatch(/^anime\/incoming\/[0-9a-f-]+\.mp4$/)
    expect(saved).toMatchObject({ size: 164, type: 'video/mp4', title: 'Серия 1', duration: 1440 })
    expect((await readFile(path.join(dir, saved.file))).length).toBe(164)
  })

  it('не оставляет временный файл, если содержимое не видео', async () => {
    await expect(
      storage.saveVideoStream(stream(Buffer.from('<html><script>alert(1)</script>')), 'hack.mp4'),
    ).rejects.toThrow('только видео')

    expect(await readdir(path.join(dir, 'anime/incoming'))).toEqual([])
  })

  it('отклоняет файл, который ffprobe не смог разобрать, и убирает его', async () => {
    probe.reject = true

    await expect(storage.saveVideoStream(stream(mp4()), 'битый.mp4')).rejects.toThrow('повреждён')
    expect(await readdir(path.join(dir, 'anime/incoming'))).toEqual([])
  })
})

describe('привязка загрузки к серии', () => {
  it('переносит файл на ключ серии anime/<releaseId>/<серия>/source-<id>.mp4', async () => {
    const uploaded = await storage.saveVideoStream(stream(mp4(32)), 'Серия 2.mp4')

    const accepted = await storage.acceptVideo(uploaded.file, target)

    expect(accepted.file).toMatch(/^anime\/16\/3\/source-[0-9a-f]{8}\.mp4$/)
    expect(accepted).toMatchObject({ size: 32, type: 'video/mp4', duration: 1440 })
    expect((await stat(path.join(dir, accepted.file))).size).toBe(32)
    expect(await readdir(path.join(dir, 'anime/incoming'))).toEqual([])
  })

  it('каждая замена серии получает новый ключ (для immutable-кэша CDN)', async () => {
    const first = await storage.acceptVideo((await storage.saveVideoStream(stream(mp4()), 'a.mp4')).file, target)
    const second = await storage.acceptVideo((await storage.saveVideoStream(stream(mp4()), 'b.mp4')).file, target)

    expect(first.file).not.toBe(second.file)
  })

  it('не даёт сослаться на файл вне anime/incoming', async () => {
    await writeFile(path.join(dir, 'secret.mp4'), mp4())
    await mkdir(path.join(dir, 'anime/16/1'), { recursive: true })
    await writeFile(path.join(dir, 'anime/16/1/source-aaaaaaaa.mp4'), mp4())

    await expect(storage.acceptVideo('../secret.mp4', target)).rejects.toThrow('не найдено')
    await expect(storage.acceptVideo('anime/incoming/../../secret.mp4', target)).rejects.toThrow('не найдено')
    await expect(storage.acceptVideo('anime/incoming/missing.mp4', target)).rejects.toThrow('не найдено')
    // Видео другой серии нельзя «забрать» себе
    await expect(storage.acceptVideo('anime/16/1/source-aaaaaaaa.mp4', target)).rejects.toThrow('не найдено')
  })

  it('не считает видео файл с чужим расширением или временный файл', async () => {
    await mkdir(path.join(dir, 'anime/incoming'), { recursive: true })
    await writeFile(path.join(dir, 'anime/incoming/note.txt'), 'текст')
    await writeFile(path.join(dir, 'anime/incoming/.upload-x.mp4'), mp4())

    await expect(storage.acceptVideo('anime/incoming/note.txt', target)).rejects.toThrow('не найдено')
    await expect(storage.acceptVideo('anime/incoming/.upload-x.mp4', target)).rejects.toThrow('не найдено')
  })
})

describe('удаление', () => {
  it('удаляет видео серии и опустевшие папки серии и релиза', async () => {
    const accepted = await storage.acceptVideo((await storage.saveVideoStream(stream(mp4()), 'a.mp4')).file, target)

    await storage.removeVideo(accepted.file)

    expect(await readdir(path.join(dir, 'anime'))).not.toContain('16')
  })

  it('удаляет и серии старого формата anime/videos', async () => {
    await mkdir(path.join(dir, 'anime/videos'), { recursive: true })
    await writeFile(path.join(dir, 'anime/videos/old.mp4'), mp4())

    await storage.removeVideo('anime/videos/old.mp4')

    expect(await readdir(path.join(dir, 'anime'))).not.toContain('videos')
  })

  it('не трогает постеры и файлы вне anime/', async () => {
    await mkdir(path.join(dir, 'anime/posters'), { recursive: true })
    await writeFile(path.join(dir, 'anime/posters/p.webp'), 'x')
    await writeFile(path.join(dir, 'secret.mp4'), mp4())

    await storage.removeVideo('anime/posters/p.webp')
    await storage.removeVideo('anime/../secret.mp4')

    expect(await readdir(path.join(dir, 'anime/posters'))).toEqual(['p.webp'])
    expect(await readdir(dir)).toContain('secret.mp4')
  })

  it('discardUpload удаляет только непривязанные загрузки', async () => {
    const uploaded = await storage.saveVideoStream(stream(mp4()), 'a.mp4')
    const accepted = await storage.acceptVideo((await storage.saveVideoStream(stream(mp4()), 'b.mp4')).file, target)

    await storage.discardUpload(accepted.file)
    await storage.discardUpload(uploaded.file)

    expect(await readdir(path.join(dir, 'anime/incoming'))).toEqual([])
    expect((await stat(path.join(dir, accepted.file))).isFile()).toBe(true)
  })
})
