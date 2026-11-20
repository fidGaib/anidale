import { ChildProcess } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { rename, stat, unlink } from 'node:fs/promises'
import path from 'node:path'

import { VideoInfo, faststart, ffmpegPath, needsFaststart, probeVideo, run } from '@/api/anime/media-probe'

/**
 * Сжатие видео для раздачи.
 *
 * Основной файл — AV1 (SVT-AV1, 10 бит) в mp4: при том же качестве он примерно вдвое меньше H.264,
 * а для аниме с его заливками и контурами выигрыш ещё больше. Платим за это временем кодирования,
 * поэтому всё происходит в фоне, а не во время загрузки.
 *
 * Запасной файл — H.264 8 бит: его играет любое устройство, включая старые iPhone и телевизоры
 * без AV1. Если исходник и так подходящий H.264, он и остаётся запасным, второй раз не кодируем.
 */

/** Длинная серия на слабом сервере кодируется часами; дольше — значит, что-то зависло. */
const ENCODE_TIMEOUT = 8 * 60 * 60_000

/** Исходник H.264 с битрейтом выше этого всё равно пережимаем: запасной файл тоже раздаётся по трафику. */
const MAX_COMPAT_BITRATE = 8_000_000

/** AV1 оставляем, только если он заметно меньше запасного файла, иначе хранить две копии незачем. */
const MIN_SAVING = 0.9

const int = (value: string | undefined, fallback: number, min: number, max: number) => {
  const parsed = Number(value)
  return Number.isInteger(parsed) && parsed >= min && parsed <= max ? parsed : fallback
}

/** Скорость/качество SVT-AV1: 0 — медленно и лучше всего, 13 — быстро. 6 — разумный баланс для сервера. */
const av1Preset = () => int(process.env.AV1_PRESET, 6, 0, 13)
/**
 * Качество AV1: меньше — лучше и тяжелее. Шкала не совпадает с x264: CRF 40 у SVT-AV1 на реальной
 * серии 1080p дал VMAF 96,8 против 95,1 у H.264 CRF 23 при файле на ~40% меньше.
 * CRF 30 оказался тяжелее самого H.264 — качество, которого на глаз не видно.
 */
const av1Crf = () => int(process.env.AV1_CRF, 40, 1, 63)

/**
 * Ограничение по короткой стороне до 1080: горизонтальное видео — до 1080p,
 * вертикальное с телефона — до 1080 по ширине. Меньшие файлы не растягиваем.
 */
const SCALE_FILTER =
  "scale='if(gte(iw,ih),-2,trunc(min(1080,iw)/2)*2)':'if(gte(iw,ih),trunc(min(1080,ih)/2)*2,-2)'"

/** Общие части команды: одна видеодорожка, первая аудиодорожка (браузер всё равно играет одну), без субтитров. */
const commonArgs = (input: string) => [
  '-v',
  'error',
  '-y',
  '-i',
  input,
  '-map',
  '0:v:0',
  '-map',
  '0:a:0?',
  '-sn',
  '-dn',
  '-vf',
  SCALE_FILTER,
  '-c:a',
  'aac',
  '-b:a',
  '128k',
  '-ac',
  '2',
  '-movflags',
  '+faststart',
  '-f',
  'mp4',
]

export const av1Args = (input: string, output: string) => [
  ...commonArgs(input),
  '-c:v',
  'libsvtav1',
  '-preset',
  String(av1Preset()),
  '-crf',
  String(av1Crf()),
  // 10 бит убирают «ступеньки» на градиентах неба и теней даже на малом битрейте
  '-pix_fmt',
  'yuv420p10le',
  // Ключевой кадр примерно раз в 10 секунд: перемотка остаётся быстрой
  '-g',
  '240',
  output,
]

export const h264Args = (input: string, output: string) => [
  ...commonArgs(input),
  '-c:v',
  'libx264',
  '-preset',
  'veryfast',
  '-crf',
  '23',
  '-pix_fmt',
  'yuv420p',
  '-profile:v',
  'high',
  output,
]

/** Как получить запасной файл: взять исходник как есть, перепаковать индекс в начало или перекодировать. */
export type CompatPlan = 'reuse' | 'faststart' | 'encode'

/**
 * Годится ли исходник как запасной файл. Браузеры играют только 8-битный H.264 в mp4:
 * 10-битный Hi10P, HEVC, VP9 и прочее перекодируем, как и слишком тяжёлый H.264.
 */
export const planCompat = (info: VideoInfo, ext: string, moovAtEnd: boolean): CompatPlan => {
  const playable =
    ext === 'mp4' &&
    info.videoCodec === 'h264' &&
    ['yuv420p', 'yuvj420p'].includes(info.pixelFormat) &&
    (!info.audioCodec || info.audioCodec === 'aac' || info.audioCodec === 'mp3')
  if (!playable || info.bitRate > MAX_COMPAT_BITRATE) return 'encode'
  return moovAtEnd ? 'faststart' : 'reuse'
}

/** Каких кодеров не хватает в установленном ffmpeg; null — самого ffmpeg нет. */
export const missingEncoders = async (): Promise<string[] | null> => {
  const result = await run(ffmpegPath(), ['-hide_banner', '-encoders'], 30_000)
  if (!result) return null
  return ['libsvtav1', 'libx264', 'aac'].filter((name) => !new RegExp(`\\s${name}\\s`).test(result.stdout))
}

export interface TranscodeResult {
  /** Новый запасной файл (полный путь) или null, если остаётся исходник. */
  compat: string | null
  /** Файл AV1 (полный путь) или null, если он не дал выигрыша. */
  av1: string | null
}

export interface TranscodeOptions {
  /** Куда класть результат: каталог и основа имени, например `<dir>/abc` → `abc-av1.mp4`, `abc-h264.mp4`. */
  outputBase: string
  /** Сообщает о запущенном ffmpeg, чтобы при остановке сервера его можно было прервать. */
  onSpawn?: (child: ChildProcess) => void
}

/** Ошибка ffmpeg с хвостом его вывода: по нему видно, что не так с файлом. */
export class EncodeError extends Error {}

const encode = async (args: string[], onSpawn?: (child: ChildProcess) => void) => {
  const result = await run(ffmpegPath(), args, ENCODE_TIMEOUT, { background: true, onSpawn })
  if (!result) throw new EncodeError('ffmpeg не найден')
  if (result.code !== 0) {
    const reason = result.stderr.trim().split('\n').slice(-3).join(' ') || `код ${result.code}`
    throw new EncodeError(`ffmpeg: ${reason}`)
  }
}

const sizeOf = async (file: string) => (await stat(file)).size

/**
 * Готовит AV1 и, если нужно, совместимую копию для одного файла.
 * Пишет во временные файлы и переименовывает только готовые: оборванное сжатие не оставит битых видео.
 */
export const transcodeFile = async (source: string, options: TranscodeOptions): Promise<TranscodeResult> => {
  const info = await probeVideo(source)
  if (!info) throw new EncodeError('ffprobe не найден')
  const ext = path.extname(source).slice(1).toLowerCase()
  const moovAtEnd = ext === 'mp4' ? await needsFaststart(source) : false
  const plan = planCompat(info, ext, moovAtEnd)

  const dir = path.dirname(options.outputBase)
  const temp = (suffix: string) => path.join(dir, `.transcode-${randomUUID()}-${suffix}.mp4`)
  const av1Temp = temp('av1')
  const compatTemp = plan === 'reuse' ? null : temp('h264')

  try {
    if (compatTemp && plan === 'encode') await encode(h264Args(source, compatTemp), options.onSpawn)
    else if (compatTemp && plan === 'faststart') await faststart(source, compatTemp)
    await encode(av1Args(source, av1Temp), options.onSpawn)

    const compatSize = await sizeOf(compatTemp ?? source)
    const keepAv1 = (await sizeOf(av1Temp)) < compatSize * MIN_SAVING

    const result: TranscodeResult = { compat: null, av1: null }
    if (compatTemp) {
      result.compat = `${options.outputBase}-h264.mp4`
      await rename(compatTemp, result.compat)
    }
    if (keepAv1) {
      result.av1 = `${options.outputBase}-av1.mp4`
      await rename(av1Temp, result.av1)
    }
    return result
  } finally {
    await unlink(av1Temp).catch(() => undefined)
    if (compatTemp) await unlink(compatTemp).catch(() => undefined)
  }
}
