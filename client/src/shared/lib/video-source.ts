/**
 * Какой файл видео отдавать браузеру.
 *
 * Сервер хранит каждое видео в двух видах: AV1 (примерно вдвое легче) и совместимую копию в H.264.
 * AV1 берём, только если браузер его умеет: старые iPhone, Safari на Intel-маках и часть
 * телевизоров его не воспроизводят, им достаётся H.264. Пока видео не сжато, AV1-файла нет.
 */

/** 10-битный AV1 Main с AAC в mp4 — именно так кодирует сервер (SVT-AV1 в media/src/video.rs). */
export const AV1_MIME = 'video/mp4; codecs="av01.0.08M.10, mp4a.40.2"'

let av1Support: boolean | null = null

export const supportsAv1 = () => {
  if (av1Support === null) {
    try {
      av1Support = typeof document !== 'undefined' && document.createElement('video').canPlayType(AV1_MIME) !== ''
    } catch {
      av1Support = false
    }
  }
  return av1Support
}

/** Для тестов: забыть закэшированный ответ браузера. */
export const resetAv1Support = (value: boolean | null = null) => {
  av1Support = value
}

/**
 * HEVC 10 бит 1080p в fMP4 через MediaSource: так сервер отдаёт исходник без перекодирования (hevc.m3u8).
 * Играют Chrome и Edge с аппаратным декодированием, Safari; Firefox и старые устройства — нет.
 */
export const HEVC_MIME = 'video/mp4; codecs="hvc1.2.4.L120.B0"'

let hevcSupport: boolean | null = null

export const supportsHevc = () => {
  if (hevcSupport === null) {
    try {
      hevcSupport = typeof MediaSource !== 'undefined' && MediaSource.isTypeSupported(HEVC_MIME)
    } catch {
      hevcSupport = false
    }
  }
  return hevcSupport
}

/** Для тестов: забыть закэшированный ответ браузера про HEVC. */
export const resetHevcSupport = (value: boolean | null = null) => {
  hevcSupport = value
}

export interface VideoFiles {
  /** Совместимая копия (H.264), есть всегда. */
  file?: string | null
  /** AV1; пустая строка — видео ещё не сжато или сжатие не дало выигрыша. */
  fileAv1?: string | null
}

export interface EpisodeFiles extends VideoFiles {
  /** Каталог HLS серии: hevc.m3u8 (копия HEVC + AV1 480p) и av1.m3u8 (= master.m3u8, только AV1); пусто — серия ещё не нарезана. */
  hls?: string | null
}

/**
 * Путь серии для плеера: HLS, если серия уже нарезана (качество подстраивается под сеть),
 * иначе обычный файл. HEVC-плейлист (исходник без пережатия, лучшая картинка) — браузерам с HEVC,
 * AV1 — браузерам с AV1. Старые браузеры (без HEVC и AV1) серии в HLS не играют.
 */
export const pickEpisodeSource = ({ hls, ...files }: EpisodeFiles, av1 = supportsAv1(), hevc = supportsHevc()) =>
  hls
    ? `${hls}/${hevc ? 'hevc.m3u8' : av1 ? 'av1.m3u8' : 'master.m3u8'}`
    : pickVideoFile(files, av1)

/** Путь лучшего файла, который сможет проиграть этот браузер. */
export const pickVideoFile = ({ file, fileAv1 }: VideoFiles, av1 = supportsAv1()) =>
  (av1 && fileAv1 ? fileAv1 : file) || ''

export interface UserVideoFiles extends VideoFiles {
  /** Каталог HLS видео пользователя: av1.m3u8 с качествами 1080/720/480; пусто — ещё не нарезано. */
  hls?: string | null
}

/**
 * Видео пользователя для плеера: src — HLS с выбором качества, если видео нарезано и браузер умеет AV1;
 * иначе лучший mp4. fallback — запасной mp4 (H.264), если HLS всё же не заиграет.
 */
export const pickUserVideoSource = ({ hls, file, fileAv1 }: UserVideoFiles, av1 = supportsAv1()) => ({
  src: hls && av1 ? `${hls}/av1.m3u8` : pickVideoFile({ file, fileAv1 }, av1),
  fallback: file || '',
})

/** Кодер видеоядра выравнивает кадр по блокам (1082 вместо 1080): подпись качества — ближайшая стандартная высота. */
const STANDARD_HEIGHTS = [2160, 1440, 1080, 720, 480, 360, 240]
export const qualityHeight = (height: number) => STANDARD_HEIGHTS.find((s) => Math.abs(s - height) <= 16) ?? height
