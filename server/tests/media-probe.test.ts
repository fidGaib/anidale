import { spawnSync } from 'node:child_process'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'

import { VideoProbeError, faststart, formatDuration, needsFaststart, probeVideo } from '@/api/anime/media-probe'

const ffmpeg = process.env.FFMPEG_PATH?.trim() || 'ffmpeg'
const hasFfmpeg = spawnSync(ffmpeg, ['-version']).status === 0

let dir: string

/** Короткий ролик, собранный ffmpeg из тестового сигнала. По умолчанию moov пишется в конец. */
const makeClip = (name: string, args: string[]) => {
  const file = path.join(dir, name)
  const result = spawnSync(ffmpeg, ['-v', 'error', '-y', ...args, file])
  if (result.status !== 0) throw new Error(result.stderr.toString())
  return file
}

beforeAll(async () => {
  dir = await mkdtemp(path.join(os.tmpdir(), 'anidale-probe-'))
})

afterAll(async () => {
  await rm(dir, { recursive: true, force: true })
})

describe('formatDuration', () => {
  it('переводит секунды в «мм:сс»', () => {
    expect(formatDuration(1440)).toBe('24:00')
    expect(formatDuration(1425.6)).toBe('23:46')
    expect(formatDuration(65)).toBe('1:05')
    expect(formatDuration(0)).toBe('')
    expect(formatDuration(Number.NaN)).toBe('')
  })
})

describe.skipIf(!hasFfmpeg)('ffprobe и faststart на настоящем видео', () => {
  it('читает длительность и размер кадра', async () => {
    const clip = makeClip('clip.mp4', [
      '-f', 'lavfi', '-i', 'testsrc=size=320x240:rate=25:duration=2',
      '-f', 'lavfi', '-i', 'sine=duration=2',
      '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-shortest',
    ])

    const info = await probeVideo(clip)

    expect(info).toMatchObject({ width: 320, height: 240, videoCodec: 'h264', audioCodec: 'aac' })
    expect(info?.duration).toBeGreaterThan(1.5)
  })

  it('отклоняет файл, который только притворяется mp4', async () => {
    const fake = path.join(dir, 'fake.mp4')
    const buf = Buffer.alloc(4096)
    buf.write('ftypisom', 4, 'latin1')
    await writeFile(fake, buf)

    await expect(probeVideo(fake)).rejects.toBeInstanceOf(VideoProbeError)
  })

  it('отклоняет файл без видеодорожки', async () => {
    const audio = makeClip('audio.mp4', ['-f', 'lavfi', '-i', 'sine=duration=1', '-c:a', 'aac'])

    await expect(probeVideo(audio)).rejects.toThrow('нет видеодорожки')
  })

  it('находит moov в конце и переносит его в начало', async () => {
    const clip = makeClip('tail.mp4', [
      '-f', 'lavfi', '-i', 'testsrc=size=160x120:rate=25:duration=1', '-c:v', 'libx264', '-pix_fmt', 'yuv420p',
    ])
    expect(await needsFaststart(clip)).toBe(true)

    const fixed = path.join(dir, 'fixed.mp4')
    expect(await faststart(clip, fixed)).toBe(true)

    expect(await needsFaststart(fixed)).toBe(false)
    expect((await probeVideo(fixed))?.duration).toBeGreaterThan(0.5)
  })

  it('возвращает null, если ffprobe нет в системе', async () => {
    const previous = process.env.FFPROBE_PATH
    process.env.FFPROBE_PATH = path.join(dir, 'no-such-ffprobe')
    try {
      await expect(probeVideo(path.join(dir, 'clip.mp4'))).resolves.toBeNull()
    } finally {
      if (previous === undefined) delete process.env.FFPROBE_PATH
      else process.env.FFPROBE_PATH = previous
    }
  })
})
