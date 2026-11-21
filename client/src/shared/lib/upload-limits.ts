import { formatFileSize } from './time'

/** Любой файл пользователя (как storage.MaxUserFile на сервере): 2 ГБ. Отдельных пределов для картинок, музыки и вложений нет. */
export const MAX_FILE_BYTES = 2 * 1024 ** 3 - 1
/** Один видеофайл: как любой файл, 2 ГБ. */
export const MAX_VIDEO_BYTES = MAX_FILE_BYTES
/** Серия целиком: сервер принимает потоком до 2 ГБ. */
export const MAX_ANIME_VIDEO_BYTES = 2 * 1024 ** 3
/** Весь запрос: ограничение nginx и сервера. Небольшой запас оставлен на служебные части multipart. */
export const MAX_REQUEST_BYTES = 2100 * 1024 * 1024
export const REQUEST_MARGIN = 256 * 1024
// mkv тоже: сервер узнаёт его по сигнатуре и сохраняет все озвучки и субтитры при нарезке HLS
const VIDEO_NAME = /\.(mp4|webm|ogv|mkv)$/i

/**
 * Видео ли это. MIME от браузера бывает пустым (например, для mkv или файла с диска),
 * поэтому смотрим ещё и расширение — окончательно формат проверит сервер по содержимому.
 */
export const isVideoFile = (file: File) => file.type.startsWith('video/') || VIDEO_NAME.test(file.name)

/**
 * Проверка перед загрузкой серий: формат и размер каждого файла.
 * Возвращает текст ошибки или пустую строку.
 */
export const validateAnimeVideos = (files: File[]): string => {
  const notVideo = files.find((file) => !isVideoFile(file))
  if (notVideo) return `«${notVideo.name}»: можно загружать только mp4, mkv, webm или ogv`
  const empty = files.find((file) => file.size === 0)
  if (empty) return `«${empty.name}» пустой`
  const tooBig = files.find((file) => file.size > MAX_ANIME_VIDEO_BYTES)
  if (tooBig) {
    return `«${tooBig.name}» больше 2 ГБ (${formatFileSize(tooBig.size)})`
  }
  return ''
}

/**
 * Проверяет файлы до отправки: каждое видео не больше 2 ГБ, всё вместе (с уже выбранными) не больше 2100 МБ.
 * Возвращает текст ошибки или пустую строку, если всё в порядке.
 */
export const validateUpload = (incoming: File[], already: File[] = []): string => {
  const tooBig = incoming.find((file) => file.type.startsWith('video/') && file.size > MAX_VIDEO_BYTES)
  if (tooBig) {
    return `«${tooBig.name}» больше 2 ГБ (${formatFileSize(tooBig.size)})`
  }
  const total = [...already, ...incoming].reduce((sum, file) => sum + file.size, 0)
  if (total > MAX_REQUEST_BYTES - REQUEST_MARGIN) {
    return `Файлы вместе занимают ${formatFileSize(total)}, а за один раз можно отправить не больше ${
      MAX_REQUEST_BYTES / 1024 / 1024
    } МБ. Уберите часть файлов или опубликуйте в несколько постов`
  }
  return ''
}
