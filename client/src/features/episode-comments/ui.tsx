import { useMutation, useQuery } from '@apollo/client'
import { FormEvent, useState } from 'react'
import { Link } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { plural } from '@/features/anime-list'
import { ReportDialog } from '@/features/report'
import { ADD_ANIME_EPISODE_COMMENT, ANIME_EPISODE_COMMENTS, DELETE_ANIME_EPISODE_COMMENT } from '@/shared/graphql/documents/anime'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { formatDateTime, toTimestamp } from '@/shared/lib/time'

import cl from './ui.module.css'

const PAGE = 30
const MAX_LENGTH = 2000

interface Props {
  episodeId: number
  episodeNumber: number
  /** Сколько комментариев всего: из данных релиза, до загрузки ленты. */
  total: number
}

/** Обсуждение серии: новые сверху, подгрузка старых, удалить может автор или админ. */
export const EpisodeComments = ({ episodeId, episodeNumber, total }: Props) => {
  const userId = useRefreshStore((store) => store.refreshData.id)
  const isAdmin = useRefreshStore((store) => Boolean(store.refreshData.isAdmin))
  const [text, setText] = useState('')
  const [hasMore, setHasMore] = useState(true)

  const { data, loading, error, fetchMore, refetch } = useQuery(ANIME_EPISODE_COMMENTS, {
    variables: { episodeId, limit: PAGE },
    fetchPolicy: 'cache-and-network',
    onCompleted: (result) => setHasMore(result.animeEpisodeComments.length >= PAGE),
  })
  const comments = data?.animeEpisodeComments ?? []

  const [add, adding] = useMutation(ADD_ANIME_EPISODE_COMMENT)
  const [remove] = useMutation(DELETE_ANIME_EPISODE_COMMENT)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const body = text.trim()
    if (!body) return
    try {
      await add({ variables: { episodeId, text: body } })
      setText('')
      await refetch()
    } catch {
      // Ошибку покажет adding.error
    }
  }

  const loadMore = async () => {
    const last = comments[comments.length - 1]
    if (!last) return
    const more = await fetchMore({
      variables: { beforeId: last.id },
      updateQuery: (prev, { fetchMoreResult }) => ({
        animeEpisodeComments: [...prev.animeEpisodeComments, ...fetchMoreResult.animeEpisodeComments],
      }),
    })
    setHasMore(more.data.animeEpisodeComments.length >= PAGE)
  }

  const count = Math.max(total, comments.length)

  return (
    <section className={cl.section} aria-label='Комментарии к серии'>
      <h2 className={cl.title}>
        Обсуждение эпизода {episodeNumber}
        <span className={cl.count}>
          {count} {plural(count, 'комментарий', 'комментария', 'комментариев')}
        </span>
      </h2>

      {userId ? (
        <form className={cl.form} onSubmit={submit}>
          <textarea
            className={cl.input}
            value={text}
            maxLength={MAX_LENGTH}
            rows={2}
            placeholder='Поделитесь впечатлениями о серии… Без спойлеров к следующим!'
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) void submit(e)
            }}
          />
          <button className={cl.send} type='submit' disabled={adding.loading || !text.trim()}>
            Отправить
          </button>
          {adding.error && <span className={cl.error}>{adding.error.message}</span>}
        </form>
      ) : (
        <p className={cl.guest}>
          <Link to='/signin'>Войдите</Link>, чтобы оставить комментарий
        </p>
      )}

      {error && <span className={cl.error}>{error.message}</span>}
      {!loading && comments.length === 0 && <p className={cl.empty}>Пока никто не написал — будьте первым</p>}

      <ul className={cl.list}>
        {comments.map((comment) => (
          <CommentItem
            key={comment.id}
            comment={comment}
            canDelete={comment.author.id === userId || isAdmin}
            canReport={!!userId && comment.author.id !== userId}
            onDelete={async () => {
              await remove({ variables: { id: comment.id } })
              await refetch()
            }}
          />
        ))}
      </ul>
      {hasMore && comments.length >= PAGE && (
        <button type='button' className={cl.more} onClick={() => void loadMore()}>
          Показать ещё
        </button>
      )}
    </section>
  )
}

interface ItemProps {
  comment: {
    id: number
    text: string
    createdAt: unknown
    author: { id?: number | null; login?: string | null; avatar?: string | null }
  }
  canDelete: boolean
  canReport: boolean
  onDelete: () => Promise<void>
}

const CommentItem = ({ comment, canDelete, canReport, onDelete }: ItemProps) => {
  const [reporting, setReporting] = useState(false)
  const author = { id: comment.author.id ?? 0, login: comment.author.login ?? '', avatar: comment.author.avatar ?? '' }
  const avatar = useSrcAvatar(author.avatar, 480)
  return (
    <li className={cl.item}>
      <Link to={`/profile/${author.id}`} className={cl.avatar}>
        {avatar ? <img src={avatar} alt='' loading='lazy' /> : <span>{author.login.slice(0, 1)}</span>}
      </Link>
      <div className={cl.body}>
        <div className={cl.head}>
          <Link to={`/profile/${author.id}`} className={cl.login}>
            {author.login}
          </Link>
          <span className={cl.date}>{formatDateTime(toTimestamp(comment.createdAt))}</span>
          {canDelete && (
            <button
              type='button'
              className={cl.delete}
              onClick={() => {
                if (window.confirm('Удалить комментарий?')) void onDelete()
              }}
            >
              Удалить
            </button>
          )}
          {canReport && (
            <button type='button' className={cl.delete} onClick={() => setReporting(true)}>
              Пожаловаться
            </button>
          )}
        </div>
        <p className={cl.text}>{comment.text}</p>
        {reporting && (
          <ReportDialog
            title='Пожаловаться на комментарий'
            target={{ type: 'episodeComment', id: comment.id }}
            onClose={() => setReporting(false)}
          />
        )}
      </div>
    </li>
  )
}
