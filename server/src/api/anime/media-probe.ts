import { ChildProcess, spawn } from 'node:child_process'
import { open } from 'node:fs/promises'
import os from 'node:os'

/**
 * Проверка и подготовка видео внешними ffprobe/ffmpeg.
 *
 * Без них сервер тоже работает (например, на машине разработчика): файл принимается
 * по сигнатуре, как раньше, а в лог пишется предупреждение. На проде ffmpeg ставится
 * пакетом (`apt install ffmpeg`), пути можно переопределить через FFPROBE_PATH и FFMPEG_PATH.
 */

/** Файл не прошёл проверку ffprobe: битый, обрезанный или без видеодорожки. */
export class VideoProbeError extends Error {}

export interface VideoInfo {
  /** Длительность в секундах, 0 если ffprobe её не знает. */
  duration: number
  width: number
  height: number
  videoCodec: string
  audioCodec: string
  /** Формат пикселей видеодорожки, например yuv420p или yuv420p10le. */
  pixelFormat: string
  /** Средний битрейт файла в бит/с; 0 — неизвестен. */
  bitRate: number
}

const ffprobePath = () => process.env.FFPROBE_PATH?.trim() || 'ffprobe'
export const ffmpegPath = () => process.env.FFMPEG_PATH?.trim() || 'ffmpeg'

/** Перекладка moov — это копирование без перекодирования, но гигабайт на медленном диске пишется не мгновенно. */
const PROBE_TIMEOUT = 60_000
const FASTSTART_TIMEOUT = 30 * 60_000

const warned = new Set<string>()
const warnMissing = (tool: string) => {
  if (warned.has(tool)) return
  warned.add(tool)
  console.warn(`${tool} не найден: видео принимается без проверки. Установите ffmpeg или задайте ${tool.toUpperCase()}_PATH`)
}

export interface RunResult {
  code: number | null
  stdout: string
  stderr: string
}

export interface RunOptions {
  /** Понизить приоритет процесса: долгое сжатие не должно тормозить сам сайт. */
  background?: boolean
  /** Получает запущенный процесс, чтобы его можно было остановить снаружи. */
  onSpawn?: (child: ChildProcess) => void
}

/** Запускает программу; null — программы нет в системе. */
export const run = (command: string, args: string[], timeout: number, options: RunOptions = {}) =>
  new Promise<RunResult | null>((resolve, reject) => {
    const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true })
    if (options.background && child.pid) {
      try {
        os.setPriority(child.pid, os.constants.priority.PRIORITY_LOW)
      } catch {
        // Нет прав менять приоритет — сжимаем с обычным
      }
    }
    options.onSpawn?.(child)
    let stdout = ''
    let stderr = ''
    const timer = setTimeout(() => child.kill('SIGKILL'), timeout)
    child.stdout.setEncoding('utf8').on('data', (chunk: string) => {
      if (stdout.length < 1_000_000) stdout += chunk
    })
    child.stderr.setEncoding('utf8').on('data', (chunk: string) => {
      // Держим хвост: причина ошибки ffmpeg обычно в последних строках
      stderr = (stderr + chunk).slice(-20_000)
    })
    child.on('error', (error: NodeJS.ErrnoException) => {
      clearTimeout(timer)
      if (error.code === 'ENOENT') resolve(null)
      else reject(error)
    })
    child.on('close', (code) => {
      clearTimeout(timer)
      resolve({ code, stdout, stderr })
    })
  })

interface ProbeStream {
  codec_type?: string
  codec_name?: string
  pix_fmt?: string
  width?: number
  height?: number
  duration?: string
}

/**
 * Читает параметры файла. null — ffprobe недоступен, проверка пропущена.
 * Если ffprobe есть, но не смог разобрать файл или в нём нет видеодорожки, — VideoProbeError.
 */
export const probeVideo = async (file: string): Promise<VideoInfo | null> => {
  const result = await run(
    ffprobePath(),
    ['-v', 'error', '-print_format', 'json', '-show_format', '-show_streams', file],
    PROBE_TIMEOUT,
  )
  if (!result) {
    warnMissing('ffprobe')
    return null
  }
  if (result.code !== 0) throw new VideoProbeError('Файл повреждён или это не видео')

  let parsed: { streams?: ProbeStream[]; format?: { duration?: string; bit_rate?: string } }
  try {
    parsed = JSON.parse(result.stdout)
  } catch {
    throw new VideoProbeError('Файл повреждён или это не видео')
  }

  const streams = parsed.streams ?? []
  // Обложка mp3/mp4 тоже «видео», но с одним кадром: у неё codec_name mjpeg/png
  const video = streams.find(
    (stream) => stream.codec_type === 'video' && !['mjpeg', 'png', 'bmp', 'gif'].includes(stream.codec_name ?? ''),
  )
  if (!video) throw new VideoProbeError('В файле нет видеодорожки')
  const audio = streams.find((stream) => stream.codec_type === 'audio')

  const duration = Number(parsed.format?.duration ?? video.duration ?? 0)
  const bitRate = Number(parsed.format?.bit_rate ?? 0)
  return {
    duration: Number.isFinite(duration) && duration > 0 ? duration : 0,
    width: video.width ?? 0,
    height: video.height ?? 0,
    videoCodec: video.codec_name ?? '',
    audioCodec: audio?.codec_name ?? '',
    pixelFormat: video.pix_fmt ?? '',
    bitRate: Number.isFinite(bitRate) && bitRate > 0 ? bitRate : 0,
  }
}

/**
 * Нужно ли переносить индекс (moov) в начало mp4. Если moov лежит после данных (mdat),
 * браузер не начнёт воспроизведение, пока не дотянется до конца файла.
 * Читаются только заголовки блоков верхнего уровня — это несколько сотен байт даже у гигабайтного файла.
 */
export const needsFaststart = async (file: string): Promise<boolean> => {
  const handle = await open(file, 'r')
  try {
    const { size } = await handle.stat()
    const header = Buffer.alloc(16)
    let offset = 0
    while (offset + 8 <= size) {
      const { bytesRead } = await handle.read(header, 0, 16, offset)
      if (bytesRead < 8) return false
      let boxSize = header.readUInt32BE(0)
      const type = header.toString('latin1', 4, 8)
      if (type === 'moov') return false
      if (type === 'mdat') return true
      if (boxSize === 1) {
        if (bytesRead < 16) return false
        boxSize = Number(header.readBigUInt64BE(8))
      } else if (boxSize === 0) {
        // Блок до конца файла: дальше ничего нет
        return false
      }
      if (boxSize < 8) return false
      offset += boxSize
    }
    return false
  } finally {
    await handle.close()
  }
}

/**
 * Переупаковывает mp4 с moov в начале (`-movflags +faststart`), без перекодирования.
 * false — ffmpeg недоступен, файл оставлен как есть.
 */
export const faststart = async (input: string, output: string): Promise<boolean> => {
  const result = await run(
    ffmpegPath(),
    ['-v', 'error', '-y', '-i', input, '-map', '0', '-c', 'copy', '-movflags', '+faststart', '-f', 'mp4', output],
    FASTSTART_TIMEOUT,
  )
  if (!result) {
    warnMissing('ffmpeg')
    return false
  }
  if (result.code !== 0) throw new VideoProbeError('Не удалось подготовить видео к воспроизведению')
  return true
}

/** Длительность для карточки серии в формате «24:00». */
export const formatDuration = (seconds: number) => {
  const total = Math.round(seconds)
  if (!Number.isFinite(total) || total <= 0) return ''
  const minutes = Math.floor(total / 60)
  if (minutes > 999) return ''
  return `${minutes}:${String(total % 60).padStart(2, '0')}`
}
