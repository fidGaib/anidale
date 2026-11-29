import { describe, expect, it } from 'vitest'

import {
  MAX_ANIME_VIDEO_BYTES,
  MAX_REQUEST_BYTES,
  MAX_VIDEO_BYTES,
  isVideoFile,
  validateAnimeVideos,
  validateUpload,
} from './upload-limits'

const MB = 1024 * 1024

/** Файл заданного размера и типа без реального содержимого в памяти. */
const file = (name: string, size: number, type = 'video/mp4') => {
  const f = new File([''], name, { type })
  Object.defineProperty(f, 'size', { value: size })
  return f
}

describe('validateUpload: проверка размера до отправки', () => {
  it('небольшие файлы проходят', () => {
    expect(validateUpload([file('a.mp4', 10 * MB)])).toBe('')
    expect(validateUpload([])).toBe('')
  })

  it('видео ровно 2 ГБ проходит, больше — нет, и в сообщении есть имя файла', () => {
    expect(validateUpload([file('ok.mp4', MAX_VIDEO_BYTES)])).toBe('')
    const message = validateUpload([file('большое.mp4', MAX_VIDEO_BYTES + 1)])
    expect(message).toContain('большое.mp4')
    expect(message).toContain('2 ГБ')
  })

  it('видео больше прежних 100 МБ теперь принимается', () => {
    expect(validateUpload([file('фильм.mp4', 1500 * MB)])).toBe('')
  })

  it('общий размер запроса считается вместе с уже выбранными файлами', () => {
    const chosen = [file('one.mp4', 1200 * MB)]
    expect(validateUpload([file('two.mp4', 800 * MB)], chosen)).toBe('')
    const message = validateUpload([file('three.mp4', 1000 * MB)], chosen)
    expect(message).toContain('2100 МБ')
  })

  it('запас на служебные части запроса: ровно 2100 МБ уже не принимается', () => {
    const exactly = [file('a.mp4', 1000 * MB), file('b.png', MAX_REQUEST_BYTES - 1000 * MB, 'image/png')]
    expect(validateUpload(exactly)).not.toBe('')
  })
})

describe('загрузка серий аниме', () => {
  it('принимает большие файлы до 2 ГБ и узнаёт видео по расширению при пустом MIME', () => {
    expect(validateAnimeVideos([file('серия.mp4', 1500 * MB, '')])).toBe('')
    expect(isVideoFile(file('серия.webm', 10, ''))).toBe(true)
    expect(validateAnimeVideos([file('серия.mp4', MAX_ANIME_VIDEO_BYTES)])).toBe('')
  })

  it('сообщает, какой файл больше 2 ГБ', () => {
    const message = validateAnimeVideos([file('огромная.mp4', MAX_ANIME_VIDEO_BYTES + 1)])
    expect(message).toContain('огромная.mp4')
    expect(message).toContain('2 ГБ')
  })

  it('отклоняет не-видео, пустые файлы и чужие контейнеры', () => {
    expect(validateAnimeVideos([file('постер.png', 10, 'image/png')])).toContain('mp4, mkv, webm или ogv')
    expect(validateAnimeVideos([file('пусто.mp4', 0)])).toContain('пустой')
    expect(validateAnimeVideos([file('кино.avi', 10, '')])).toContain('mp4, mkv, webm или ogv')
  })

  it('принимает mkv без MIME: сервер сохранит все дорожки', () => {
    expect(validateAnimeVideos([file('серия.mkv', 10, '')])).toBe('')
  })
})
