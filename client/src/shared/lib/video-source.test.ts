import { afterEach, describe, expect, it } from 'vitest'

import { pickEpisodeSource, pickVideoFile, resetAv1Support, supportsAv1 } from './video-source'

afterEach(() => resetAv1Support())

describe('выбор файла видео', () => {
  it('отдаёт AV1 браузеру, который его умеет', () => {
    expect(pickVideoFile({ file: 'videos/a-h264.mp4', fileAv1: 'videos/a-av1.mp4' }, true)).toBe('videos/a-av1.mp4')
  })

  it('отдаёт H.264 без поддержки AV1 и пока видео не сжато', () => {
    expect(pickVideoFile({ file: 'videos/a.mp4', fileAv1: 'videos/a-av1.mp4' }, false)).toBe('videos/a.mp4')
    expect(pickVideoFile({ file: 'videos/a.mp4', fileAv1: '' }, true)).toBe('videos/a.mp4')
    expect(pickVideoFile({ file: null, fileAv1: null }, true)).toBe('')
  })

  it('запоминает ответ браузера', () => {
    resetAv1Support(true)
    expect(supportsAv1()).toBe(true)
    expect(pickVideoFile({ file: 'a.mp4', fileAv1: 'a-av1.mp4' })).toBe('a-av1.mp4')
  })

  it('у нарезанной серии берёт лучший плейлист, который умеет браузер', () => {
    expect(pickEpisodeSource({ hls: 'anime/hls/x' }, true, true)).toBe('anime/hls/x/hevc.m3u8')
    expect(pickEpisodeSource({ hls: 'anime/hls/x' }, true, false)).toBe('anime/hls/x/av1.m3u8')
    expect(pickEpisodeSource({ hls: 'anime/hls/x' }, false, false)).toBe('anime/hls/x/master.m3u8')
    expect(pickEpisodeSource({ hls: '', file: 'a.mp4' }, false, true)).toBe('a.mp4')
  })
})
