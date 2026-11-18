import { createGraphQLError } from 'graphql-yoga'
import http from 'node:http'
import { mkdtemp, readdir, rm } from 'node:fs/promises'
import { AddressInfo } from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

const state = vi.hoisted(() => ({ dir: '', allowed: true }))

// Хранилище — во временном каталоге, проверка администратора — управляемая заглушка
vi.mock('@/config', () => ({
  get storagePath() {
    return state.dir
  },
}))

vi.mock('@/api/anime/access', () => ({
  requireAdmin: vi.fn(async () => {
    if (!state.allowed) throw createGraphQLError('Нет доступа')
    return { id: 1, role: 'admin', isActivated: true }
  }),
}))

// Фикстуры — не настоящее видео: ffprobe/ffmpeg проверяются отдельно в media-probe.test.ts
vi.mock('@/api/anime/media-probe', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/anime/media-probe')>()),
  probeVideo: vi.fn(async () => null),
  needsFaststart: vi.fn(async () => false),
}))

const { uploadAnimeVideo } = await import('@/handlers/anime-upload')

const mp4 = (size = 64) => {
  const buf = Buffer.alloc(size)
  buf.write('ftypisom', 4, 'latin1')
  return buf
}

let server: http.Server
let base: string

beforeAll(async () => {
  server = http.createServer((req, res) => {
    if (!uploadAnimeVideo(req, res)) {
      res.writeHead(404)
      res.end()
    }
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
})

afterAll(async () => {
  await new Promise<void>((resolve) => server.close(() => resolve()))
})

beforeEach(async () => {
  state.dir = await mkdtemp(path.join(os.tmpdir(), 'anidale-upload-'))
  state.allowed = true
})

afterEach(async () => {
  await rm(state.dir, { recursive: true, force: true })
})

const upload = (body: Buffer, headers: Record<string, string> = {}) =>
  fetch(`${base}/uploads/anime/video`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/octet-stream', ...headers },
    body,
  })

describe('потоковая загрузка серии', () => {
  it('пишет присланный файл на диск и возвращает путь', async () => {
    const response = await upload(mp4(), { 'X-File-Name': encodeURIComponent('Серия 1.mp4') })

    expect(response.status).toBe(200)
    await expect(response.json()).resolves.toMatchObject({
      file: expect.stringMatching(/^anime\/incoming\/.+\.mp4$/),
      size: 64,
      type: 'video/mp4',
      title: 'Серия 1',
    })
    expect(await readdir(path.join(state.dir, 'anime/incoming'))).toHaveLength(1)
  })

  it('не пускает без прав администратора', async () => {
    state.allowed = false

    const response = await upload(mp4())

    expect(response.status).toBe(403)
    await expect(response.json()).resolves.toMatchObject({ message: 'Нет доступа' })
  })

  it('отклоняет не-видео и не оставляет мусор', async () => {
    const response = await upload(Buffer.from('<html><script>alert(1)</script>'))

    expect(response.status).toBe(400)
    expect(await readdir(path.join(state.dir, 'anime/incoming'))).toEqual([])
  })

  it('удаляет файл по запросу клиента', async () => {
    const saved = (await (await upload(mp4())).json()) as { file: string }

    const response = await fetch(`${base}/uploads/anime/video?file=${encodeURIComponent(saved.file)}`, {
      method: 'DELETE',
    })

    expect(response.status).toBe(204)
    expect(await readdir(path.join(state.dir, 'anime/incoming'))).toEqual([])
  })

  it('DELETE не удаляет уже привязанную серию', async () => {
    const { mkdir, writeFile } = await import('node:fs/promises')
    await mkdir(path.join(state.dir, 'anime/16/1'), { recursive: true })
    await writeFile(path.join(state.dir, 'anime/16/1/source-aaaaaaaa.mp4'), mp4())

    const response = await fetch(
      `${base}/uploads/anime/video?file=${encodeURIComponent('anime/16/1/source-aaaaaaaa.mp4')}`,
      { method: 'DELETE' },
    )

    expect(response.status).toBe(204)
    expect(await readdir(path.join(state.dir, 'anime/16/1'))).toEqual(['source-aaaaaaaa.mp4'])
  })

  it('не отдаёт 404 на чужие адреса', async () => {
    const response = await fetch(`${base}/graphql`)

    expect(response.status).toBe(404)
  })
})
