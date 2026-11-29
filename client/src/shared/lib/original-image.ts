/**
 * Картинки, отправленные без сжатия. Рядом с webp-вариантами сервер хранит исходный файл
 * (<путь>-orig.<формат>), а в ленте показывается миниатюра с подписью «4K · 12,3 МБ».
 * Оригинал загружается только по клику, с прогрессом, как в Телеграме.
 */
import { storageUrl } from '@/shared/config'

import { formatFileSize } from './time'

/** Исходник картинки: адрес, вес и размер в пикселях (0 — неизвестен). */
export interface OriginalImage {
  src: string
  size: number
  width: number
  height: number
}

/** Поля оригинала в данных картинки: путь (пусто — сжата), вес в байтах, размер в px. */
export interface OriginalFields {
  original: string
  originalSize: number
  width: number
  height: number
}

type RawOriginal = {
  original?: string | null
  originalSize?: number | null
  width?: number | null
  height?: number | null
} | null

/** Поля оригинала из ответа GraphQL с пустыми значениями вместо null. */
export const originalFields = (image: RawOriginal): OriginalFields => ({
  original: image?.original ?? '',
  originalSize: image?.originalSize ?? 0,
  width: image?.width ?? 0,
  height: image?.height ?? 0,
})

/** Оригинал из полей GraphQL или undefined, если картинку отправили сжатой. */
export const toOriginal = (image?: RawOriginal): OriginalImage | undefined =>
  image?.original
    ? {
        src: storageUrl(image.original),
        size: image.originalSize ?? 0,
        width: image.width ?? 0,
        height: image.height ?? 0,
      }
    : undefined

/** Разрешение коротко: 8K, 4K, 2K по длинной стороне, иначе «1600×900». */
export const resolutionLabel = (width: number, height: number) => {
  const long = Math.max(width, height)
  if (!long) return ''
  if (long >= 7680) return '8K'
  if (long >= 3840) return '4K'
  if (long >= 2560) return '2K'
  return `${width}×${height}`
}

/** «4K · 12,3 МБ»: подпись на миниатюре и в просмотре. */
export const originalLabel = (original: OriginalImage) =>
  [resolutionLabel(original.width, original.height), original.size ? formatFileSize(original.size) : '']
    .filter(Boolean)
    .join(' · ')

/** Форматы, которые браузер покажет сам; остальные (tiff и т. п.) только скачиваются. */
const DISPLAYABLE = /\.(jpe?g|png|webp|avif|bmp|gif|ico)$/i
export const isDisplayable = (src: string) => DISPLAYABLE.test(src.split('?')[0])

/**
 * Скачивает файл, сообщая долю загруженного (0…1; NaN — сервер не сказал размер).
 * Куки входа уходят с запросом: оригиналы из сообщений и закрытых записей проверяются по правам.
 */
export const fetchWithProgress = async (
  url: string,
  onProgress: (part: number) => void,
  signal?: AbortSignal,
): Promise<Blob> => {
  const response = await fetch(url, { credentials: 'include', signal })
  if (!response.ok) throw new Error(`Не удалось загрузить оригинал (${response.status})`)
  const total = Number(response.headers.get('Content-Length')) || 0
  const type = response.headers.get('Content-Type') || ''
  if (!response.body) {
    const blob = await response.blob()
    onProgress(1)
    return blob
  }
  const reader = response.body.getReader()
  const chunks: Uint8Array[] = []
  let received = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    chunks.push(value)
    received += value.length
    onProgress(total ? received / total : NaN)
  }
  onProgress(1)
  return new Blob(chunks as BlobPart[], { type })
}
