import { useMutation, useQuery } from '@apollo/client'
import { FormEvent, useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { plural } from '@/features/anime-list'
import { ReportDialog } from '@/features/report'
import {
  ANIME_REVIEWS,
  DELETE_ANIME_REVIEW,
  LIKE_ANIME_REVIEW,
  SAVE_ANIME_REVIEW,
} from '@/shared/graphql/documents/reviews'
import type { AnimeReviewFieldsFragment } from '@/shared/graphql/gql/graphql'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { formatDateTime, toTimestamp } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'
import { Tabs } from '@/shared/ui/tabs'

import { lengthHint, REVIEW_MAX, REVIEW_MIN, ReviewSort, scoreTone, wasEdited } from './model'
import cl from './ui.module.css'

const PAGE = 10
const SCORES = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]

/** Рецензии на странице релиза: своя рецензия (форма), список новых или полезных, «Полезно», жалобы. */
export const AnimeReviews = ({ releaseId }: { releaseId: number }) => {
  const userId = useRefreshStore((store) => store.refreshData.id)
  const isAdmin = useRefreshStore((store) => Boolean(store.refreshData.isAdmin))
  const [sort, setSort] = useState<ReviewSort>('new')
  const [limit, setLimit] = useState(PAGE)
  const [editing, setEditing] = useState(false)

  const { data, previousData, loading, error, refetch } = useQuery(ANIME_REVIEWS, {
    variables: { releaseId, sort, limit, offset: 0 },
    fetchPolicy: 'cache-and-network',
  })
  // Пока грузится другой порядок или следующая страница — показываем прежний список, без мигания
  const release = (data ?? previousData)?.animeRelease
  const total = release?.reviewsCount ?? 0
  const mine = release?.myReview ?? null
  const reviews = release?.reviews ?? []

  const [remove] = useMutation(DELETE_ANIME_REVIEW)
  const onDelete = async (id: number) => {
    if (!window.confirm('Удалить рецензию? Это нельзя отменить.')) return
    await remove({ variables: { id } })
    setEditing(false)
    await refetch()
  }

  return (
    <section className={cl.section} aria-label='Рецензии'>
      <header className={cl.head}>
        <h2 className={cl.title}>Рецензии</h2>
        {total > 0 && (
          <span className={cl.count}>
            {total} {plural(total, 'рецензия', 'рецензии', 'рецензий')}
          </span>
        )}
      </header>

      {!userId ? (
        <p className={cl.guest}>
          <Link to='/signin'>Войдите</Link>, чтобы написать рецензию
        </p>
      ) : mine && !editing ? null : (
        <ReviewForm
          releaseId={releaseId}
          initial={mine}
          onDone={() => {
            setEditing(false)
            void refetch()
          }}
          onCancel={mine ? () => setEditing(false) : undefined}
        />
      )}

      {mine && !editing && (
        <div className={cl.mine}>
          <span className={cl.mineLabel}>Ваша рецензия</span>
          <ReviewItem review={mine} canDelete canReport={false} canLike={false} onDelete={() => void onDelete(mine.id)}>
            <button type='button' className={cl.link} onClick={() => setEditing(true)}>
              Изменить
            </button>
          </ReviewItem>
        </div>
      )}

      {total > 1 && (
        <Tabs
          className={cl.tabs}
          value={sort}
          onChange={(next) => {
            setSort(next)
            setLimit(PAGE)
          }}
          items={[
            { id: 'new', title: 'Новые' },
            { id: 'top', title: 'Полезные' },
          ]}
        />
      )}

      {error && <span className={cl.error}>{error.message}</span>}
      {!loading && total === 0 && !mine && <p className={cl.empty}>Рецензий пока нет — напишите первую</p>}

      <ul className={cl.list}>
        {reviews
          .filter((review) => review.id !== mine?.id)
          .map((review) => (
            <li key={review.id}>
              <ReviewItem
                review={review}
                canDelete={isAdmin}
                canReport={!!userId}
                canLike={!!userId}
                onDelete={() => void onDelete(review.id)}
              />
            </li>
          ))}
      </ul>
      {reviews.length >= limit && reviews.length < total && (
        <Btn className={cl.more} disabled={loading} onClick={() => setLimit((n) => n + PAGE)}>
          Показать ещё
        </Btn>
      )}
    </section>
  )
}

interface FormProps {
  releaseId: number
  initial: AnimeReviewFieldsFragment | null
  onDone: () => void
  onCancel?: () => void
}

const ReviewForm = ({ releaseId, initial, onDone, onCancel }: FormProps) => {
  const [score, setScore] = useState(initial?.score ?? 0)
  const [text, setText] = useState(initial?.text ?? '')
  const [spoiler, setSpoiler] = useState(initial?.spoiler ?? false)
  const [save, saving] = useMutation(SAVE_ANIME_REVIEW)
  const length = text.trim().length
  const ready = score > 0 && length >= REVIEW_MIN && length <= REVIEW_MAX

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!ready) return
    try {
      await save({ variables: { input: { releaseId, score, text: text.trim(), spoiler } } })
      onDone()
    } catch {
      // Ошибку покажет saving.error
    }
  }

  return (
    <form className={cl.form} onSubmit={submit}>
      <div className={cl.scores} role='radiogroup' aria-label='Оценка'>
        <span className={cl.scoresLabel}>Оценка</span>
        {SCORES.map((n) => (
          <button
            key={n}
            type='button'
            role='radio'
            aria-checked={score === n}
            className={`${cl.scoreBtn} ${score === n ? cl[scoreTone(n)] : ''}`}
            onClick={() => setScore(n)}
          >
            {n}
          </button>
        ))}
      </div>
      <textarea
        className={cl.input}
        value={text}
        rows={6}
        maxLength={REVIEW_MAX + 100}
        placeholder='Что понравилось и что нет: сюжет, персонажи, рисовка, музыка. Не короче 100 символов.'
        onChange={(e) => setText(e.target.value)}
        aria-label='Текст рецензии'
      />
      <div className={cl.formFoot}>
        <label className={cl.check}>
          <input type='checkbox' checked={spoiler} onChange={(e) => setSpoiler(e.target.checked)} />
          Есть спойлеры
        </label>
        <span className={`${cl.hint} ${length > 0 && length < REVIEW_MIN ? cl.hintWarn : ''}`}>{lengthHint(length)}</span>
        <span className={cl.formActions}>
          {onCancel && (
            <Btn variant='ghost' onClick={onCancel}>
              Отмена
            </Btn>
          )}
          <Btn variant='primary' type='submit' disabled={!ready || saving.loading}>
            {initial ? 'Сохранить' : 'Опубликовать'}
          </Btn>
        </span>
      </div>
      {score === 0 && length >= REVIEW_MIN && <span className={cl.hint}>Поставьте оценку от 1 до 10</span>}
      {saving.error && <span className={cl.error}>{saving.error.message}</span>}
    </form>
  )
}

interface ItemProps {
  review: AnimeReviewFieldsFragment
  canDelete: boolean
  canReport: boolean
  canLike: boolean
  onDelete: () => void
  children?: React.ReactNode
}

const ReviewItem = ({ review, canDelete, canReport, canLike, onDelete, children }: ItemProps) => {
  const [open, setOpen] = useState(!review.spoiler)
  const [expanded, setExpanded] = useState(false)
  const [reporting, setReporting] = useState(false)
  const [like, liking] = useMutation(LIKE_ANIME_REVIEW)
  const author = { id: review.author.id ?? 0, login: review.author.login ?? '', avatar: review.author.avatar ?? '' }
  const avatar = useSrcAvatar(author.avatar, 480)
  const created = toTimestamp(review.createdAt)
  const edited = wasEdited(created, toTimestamp(review.updatedAt))
  const long = review.text.length > 700

  return (
    <article className={cl.item}>
      <div className={cl.itemHead}>
        <Link to={`/profile/${author.id}`} className={cl.avatar}>
          {avatar ? <img src={avatar} alt='' loading='lazy' /> : <span>{author.login.slice(0, 1)}</span>}
        </Link>
        <div className={cl.who}>
          <Link to={`/profile/${author.id}`} className={cl.login}>
            {author.login}
          </Link>
          <span className={cl.date}>
            {formatDateTime(created)}
            {edited ? ' • изменено' : ''}
          </span>
        </div>
        <span className={`${cl.score} ${cl[scoreTone(review.score)]}`} title='Оценка'>
          {review.score}
        </span>
      </div>

      {open ? (
        <p className={`${cl.text} ${long && !expanded ? cl.clamped : ''}`}>{review.text}</p>
      ) : (
        <button type='button' className={cl.spoiler} onClick={() => setOpen(true)}>
          Рецензия со спойлерами — показать
        </button>
      )}
      {open && long && (
        <button type='button' className={cl.link} onClick={() => setExpanded((v) => !v)}>
          {expanded ? 'Свернуть' : 'Читать полностью'}
        </button>
      )}

      <div className={cl.actions}>
        {canLike ? (
          <button
            type='button'
            className={`${cl.useful} ${review.liked ? cl.usefulOn : ''}`}
            aria-pressed={review.liked}
            disabled={liking.loading}
            onClick={() => void like({ variables: { id: review.id, like: !review.liked } }).catch(() => undefined)}
          >
            Полезно{review.likes > 0 ? ` · ${review.likes}` : ''}
          </button>
        ) : (
          review.likes > 0 && (
            <span className={cl.usefulCount}>
              {review.likes} {plural(review.likes, 'человек счёл', 'человека сочли', 'человек сочли')} полезной
            </span>
          )
        )}
        {children}
        {canDelete && (
          <button type='button' className={cl.link} onClick={onDelete}>
            Удалить
          </button>
        )}
        {canReport && (
          <button type='button' className={cl.link} onClick={() => setReporting(true)}>
            Пожаловаться
          </button>
        )}
      </div>
      {liking.error && <span className={cl.error}>{liking.error.message}</span>}
      {reporting && (
        <ReportDialog
          title='Пожаловаться на рецензию'
          target={{ type: 'review', id: review.id }}
          onClose={() => setReporting(false)}
        />
      )}
    </article>
  )
}
