/** Длина рецензии — как на сервере (anime.ReviewMinLength / ReviewMaxLength). */
export const REVIEW_MIN = 100
export const REVIEW_MAX = 10000

/** Порядок списка: новые или самые полезные. */
export type ReviewSort = 'new' | 'top'

/** Подсказка под полем: сколько ещё написать или сколько осталось. */
export const lengthHint = (length: number) => {
  if (length < REVIEW_MIN) return `Ещё ${REVIEW_MIN - length} симв. до минимума`
  if (length > REVIEW_MAX) return `Длиннее на ${length - REVIEW_MAX} симв.`
  return `${length} / ${REVIEW_MAX}`
}

/** Тон оценки для цвета значка: 8–10 — хорошо, 5–7 — средне, ниже — плохо. */
export const scoreTone = (score: number): 'good' | 'mixed' | 'bad' =>
  score >= 8 ? 'good' : score >= 5 ? 'mixed' : 'bad'

/** Рецензию правили позже, чем через минуту после публикации. */
export const wasEdited = (createdAt: number, updatedAt: number) => updatedAt - createdAt > 60_000
