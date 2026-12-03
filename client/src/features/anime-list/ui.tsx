import { useMutation } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { ANIME_RELEASE, SAVE_ANIME_LIST_ENTRY } from '@/shared/graphql/documents/anime'

import cl from './ui.module.css'

export const LIST_STATUSES = [
  { value: 'watching', label: 'Смотрю' },
  { value: 'planned', label: 'Запланировано' },
  { value: 'completed', label: 'Просмотрено' },
  { value: 'dropped', label: 'Брошено' },
] as const

export const listStatusLabel = (status: string) => LIST_STATUSES.find((s) => s.value === status)?.label ?? ''

interface Props {
  releaseId: number
  /** Вошёл ли пользователь: гостю показываем приглашение войти. */
  signedIn: boolean
  status: string
  score: number | null
  rating: { average: number; votes: number }
}

/** Статус в списке, оценка 1–10 и средняя оценка релиза. */
export const AnimeListControls = ({ releaseId, signedIn, status, score, rating }: Props) => {
  const [hover, setHover] = useState<number | null>(null)
  const [save, { loading, error }] = useMutation(SAVE_ANIME_LIST_ENTRY, {
    // Средняя оценка и счётчики списков считаются на сервере — перечитываем релиз
    refetchQueries: [{ query: ANIME_RELEASE, variables: { id: releaseId } }],
    awaitRefetchQueries: true,
  })

  const update = (nextStatus: string, nextScore: number | null) =>
    void save({ variables: { releaseId, status: nextStatus, score: nextScore } }).catch(() => {
      // Ошибка показывается ниже
    })

  const shown = hover ?? score ?? 0

  return (
    <div className={cl.box}>
      <div className={cl.rating}>
        <span className={cl.average}>{rating.votes > 0 ? rating.average.toFixed(1) : '—'}</span>
        <span className={cl.votes}>
          {rating.votes > 0 ? `${rating.votes} ${plural(rating.votes, 'оценка', 'оценки', 'оценок')}` : 'Оценок пока нет'}
        </span>
      </div>

      {signedIn ? (
        <div className={cl.controls}>
          <div className={cl.statuses} role='group' aria-label='Список'>
            {LIST_STATUSES.map((item) => (
              <button
                key={item.value}
                type='button'
                disabled={loading}
                className={`${cl.status} ${status === item.value ? cl.statusActive : ''}`}
                aria-pressed={status === item.value}
                // Повторное нажатие убирает статус
                onClick={() => update(status === item.value ? '' : item.value, score)}
              >
                {item.label}
              </button>
            ))}
          </div>
          <div className={cl.stars} role='radiogroup' aria-label='Ваша оценка' onMouseLeave={() => setHover(null)}>
            {Array.from({ length: 10 }, (_, i) => i + 1).map((value) => (
              <button
                key={value}
                type='button'
                role='radio'
                aria-checked={score === value}
                aria-label={`Оценка ${value}`}
                disabled={loading}
                className={`${cl.star} ${value <= shown ? cl.starOn : ''}`}
                onMouseEnter={() => setHover(value)}
                onClick={() => update(status, score === value ? null : value)}
              >
                {value}
              </button>
            ))}
            <span className={cl.myScore}>{score ? `Ваша оценка: ${score}` : 'Оцените'}</span>
          </div>
          {error && <span className={cl.error}>{error.message}</span>}
        </div>
      ) : (
        <p className={cl.guest}>
          <Link to='/signin'>Войдите</Link>, чтобы добавить в список и оценить
        </p>
      )}
    </div>
  )
}

export const plural = (n: number, one: string, few: string, many: string) => {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return one
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few
  return many
}
