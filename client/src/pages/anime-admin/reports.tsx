import { useMutation, useQuery } from '@apollo/client'
import { Link } from 'react-router-dom'

import { REPORTED_POSTS, RESOLVE_POST_REPORTS } from '@/shared/graphql/documents/posts'
import { imageUrl } from '@/shared/lib/image-source'
import { formatDateTime, toTimestamp } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const REASONS: Record<string, string> = {
  spam: 'Спам',
  abuse: 'Оскорбления',
  adult: 'Для взрослых',
  violence: 'Насилие',
  other: 'Другое',
}

/** Модерация: посты с открытыми жалобами. Удалить пост или отклонить жалобы. */
export const ReportsPanel = () => {
  const { data, loading, error, refetch } = useQuery(REPORTED_POSTS, {
    variables: { limit: 50 },
    fetchPolicy: 'cache-and-network',
  })
  const [resolve, resolving] = useMutation(RESOLVE_POST_REPORTS)
  const items = data?.reportedPosts ?? []

  const decide = async (postId: number, remove: boolean) => {
    if (remove && !window.confirm('Удалить пост? Это нельзя отменить.')) return
    try {
      await resolve({ variables: { postId, remove } })
      await refetch()
    } catch {
      // Ошибку покажет resolving.error
    }
  }

  return (
    <section className={cl.panel}>
      <FormError>{error?.message || resolving.error?.message}</FormError>
      {loading && items.length === 0 && <Empty>Загружаем жалобы…</Empty>}
      {!loading && items.length === 0 && <Empty>Открытых жалоб нет</Empty>}
      <div className={cl.rows}>
        {items.map(({ post, reasons, reportsCount, lastReportAt }) => {
          const image = post.images?.[0]
          const author = post.community ? post.community.name : post.user?.login
          return (
            <div className={cl.report} key={post.id}>
              {image ? (
                <img className={cl.reportImage} src={imageUrl(image.medium ?? image.small ?? '', 480)} alt='' />
              ) : (
                <span className={cl.reportImage} />
              )}
              <div className={cl.rowMain}>
                <b>
                  {author || 'Автор неизвестен'} · {formatDateTime(toTimestamp(post.date))}
                </b>
                <p className={cl.reportText}>{post.description || (post.videos?.length ? 'Видео без текста' : 'Без текста')}</p>
                <small>
                  {reportsCount} жалоб(ы), последняя {formatDateTime(toTimestamp(lastReportAt))}:{' '}
                  {reasons.map((r) => `${REASONS[r.reason] ?? r.reason} ×${r.count}`).join(', ')}
                </small>
                <Link className={cl.reportLink} to={`/feed?post=${post.id}`}>
                  Открыть пост
                </Link>
              </div>
              <div className={cl.reportActions}>
                <Btn disabled={resolving.loading} onClick={() => void decide(post.id ?? 0, false)}>
                  Оставить
                </Btn>
                <Btn variant='danger' disabled={resolving.loading} onClick={() => void decide(post.id ?? 0, true)}>
                  Удалить пост
                </Btn>
              </div>
            </div>
          )
        })}
      </div>
      <p className={cl.hint}>«Оставить» закрывает жалобы на пост; новые жалобы на него появятся здесь снова.</p>
    </section>
  )
}
