/** Причины жалоб — те же ключи, что принимает сервер (post.ReportReasons). */
export const REPORT_REASONS: { key: string; title: string }[] = [
  { key: 'spam', title: 'Спам' },
  { key: 'abuse', title: 'Оскорбление' },
  { key: 'adult', title: 'Материал для взрослых' },
  { key: 'violence', title: 'Насилие' },
  { key: 'other', title: 'Другое' },
]

export const reasonTitle = (key: string) => REPORT_REASONS.find((r) => r.key === key)?.title ?? key

/** На что жалуются (колонка "targetType" на сервере). */
export type ReportTarget = 'user' | 'comment' | 'episodeComment' | 'message' | 'community' | 'review'

export const TARGET_TITLES: Record<ReportTarget, string> = {
  user: 'Профиль',
  comment: 'Комментарий',
  episodeComment: 'Комментарий к серии',
  message: 'Личное сообщение',
  community: 'Сообщество',
  review: 'Рецензия',
}

/** Варианты срока блокировки: дни, 0 — навсегда. */
export const BAN_TERMS: { days: number; title: string }[] = [
  { days: 1, title: '1 день' },
  { days: 7, title: '7 дней' },
  { days: 30, title: '30 дней' },
  { days: 365, title: 'Год' },
  { days: 0, title: 'Навсегда' },
]
