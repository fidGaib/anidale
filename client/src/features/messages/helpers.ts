import type { CSSProperties } from 'react'

import { ChatMessage, ReplyPreview } from './module'

export const LONG_PRESS_MS = 500

/** Краткое описание сообщения для списка диалогов. */
export const preview = (message: ChatMessage | null, myId: number) => {
  if (!message) return ''
  const prefix = message.senderId === myId ? 'Вы: ' : ''
  if (message.text) return prefix + message.text
  const first = message.attachments[0]
  if (!first) return prefix
  const label =
    first.kind === 'image' ? 'Фото' : first.kind === 'audio' ? 'Аудио' : first.kind === 'video' ? 'Видео' : first.name
  return `${prefix}${label}${message.attachments.length > 1 ? ` и ещё ${message.attachments.length - 1}` : ''}`
}

/** Что показать вместо текста в цитате ответа: сам текст или тип вложения. */
export const replyLabel = (reply: ReplyPreview) => {
  if (reply.text) return reply.text
  if (reply.attachmentKind === 'image') return 'Фото'
  if (reply.attachmentKind === 'audio') return 'Аудио'
  if (reply.attachmentKind === 'video') return 'Видео'
  return reply.attachmentName || 'Вложение'
}

/**
 * Сколько из 6 колонок альбома занимает фото номер index из count — раскладка плиткой, как в Telegram:
 * 2 — пополам, 3 — одно сверху и два под ним, 4 — сетка 2×2, дальше ряды по три
 * (лишние сверху: два — пополам, одно — во всю ширину).
 */
export const albumSpan = (count: number, index: number): number => {
  if (count <= 1) return 6
  if (count === 2 || count === 4) return 3
  if (count === 3) return index === 0 ? 6 : 3
  const rest = count % 3
  if (rest === 2 && index < 2) return 3
  if (rest === 1 && index === 0) return 6
  return 2
}

/**
 * Стиль плитки альбома: ширина в колонках и пропорции. Одно фото — свои пропорции (если известны),
 * в пределах от вытянутого по высоте до широкого; во всю ширину альбома — пониже; остальные — квадраты.
 */
export const albumTileStyle = (count: number, index: number, width?: number, height?: number): CSSProperties => {
  const span = albumSpan(count, index)
  if (count === 1) {
    const ratio = width && height ? Math.min(Math.max(width / height, 0.6), 1.8) : 1
    return { aspectRatio: String(ratio) }
  }
  return { gridColumn: `span ${span}`, aspectRatio: span === 6 ? '16 / 10' : '1' }
}
