import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { BanDialog, ReportTarget, TARGET_TITLES, reasonTitle } from '@/features/report'
import { BANNED_USERS, MODERATION_REPORTS, RESOLVE_REPORTS, UNBAN_USER } from '@/shared/graphql/documents/moderation'
import { REPORTED_POSTS, RESOLVE_POST_REPORTS } from '@/shared/graphql/documents/posts'
import { imageUrl } from '@/shared/lib/image-source'
import { formatDateTime, toTimestamp } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'
import { Empty, FormError } from '@/shared/ui/notice'

import cl from './ui.module.css'

const reasonsText = (list: { reason: string; count: number }[]) =>
  list.map((r) => `${reasonTitle(r.reason)} ×${r.count}`).join(', ')

/** Модерация: жалобы на посты, на остальное (профили, комментарии, сообщения, сообщества) и блокировки. */
export const ReportsPanel = () => {
  const [ban, setBan] = useState<{ id: number; login: string; done?: () => void } | null>(null)
  return (
    <>
      <h3 className={cl.sectionTitle}>Посты</h3>
      <PostReports onBan={setBan} />
      <h3 className={cl.sectionTitle}>Профили, комментарии, сообщения, сообщества</h3>
      <OtherReports onBan={setBan} />
      <h3 className={cl.sectionTitle}>Заблокированные</h3>
      <BannedList />
      {ban && <BanDialog user={ban} onClose={() => setBan(null)} onDone={ban.done} />}
    </>
  )
}

type BanTarget = { id: number; login: string; done?: () => void }

/** Посты с открытыми жалобами: удалить пост, отклонить жалобы или заблокировать автора. */
const PostReports = ({ onBan }: { onBan: (u: BanTarget) => void }) => {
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
        {items.map(({ post, reasons, reportsCount, lastReportAt, aiNote }) => {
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
                  {reasonsText(reasons)}
                </small>
                {aiNote && <small className={cl.aiNote}>ИИ: {aiNote}</small>}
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
                {post.user?.id && !post.community && (
                  <Btn variant='danger' onClick={() => onBan({ id: post.user?.id ?? 0, login: post.user?.login ?? '' })}>
                    Заблокировать автора
                  </Btn>
                )}
              </div>
            </div>
          )
        })}
      </div>
      <p className={cl.hint}>Жалобы с пометкой «ИИ» создала проверка GigaChat — решение всё равно за вами. «Оставить» закрывает жалобы на пост; новые жалобы на него появятся здесь снова.</p>
    </section>
  )
}

const targetLink = (type: string, id: number, authorId: number) => {
  if (type === 'user') return `/profile/${id}`
  if (type === 'community') return `/community/${id}`
  return authorId ? `/profile/${authorId}` : ''
}

/** Жалобы на всё, кроме постов: отклонить, удалить комментарий, заблокировать автора. */
const OtherReports = ({ onBan }: { onBan: (u: BanTarget) => void }) => {
  const { data, loading, error, refetch } = useQuery(MODERATION_REPORTS, {
    variables: { limit: 50 },
    fetchPolicy: 'cache-and-network',
  })
  const [resolve, resolving] = useMutation(RESOLVE_REPORTS)
  const items = data?.moderationReports ?? []

  const decide = async (targetType: string, targetId: number, action: 'dismiss' | 'remove' | 'ban') => {
    if (action === 'remove' && !window.confirm('Удалить? Это нельзя отменить.')) return
    try {
      await resolve({ variables: { targetType, targetId, action } })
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
        {items.map((t) => {
          const link = targetLink(t.type, t.id, t.authorId)
          const removable = t.type === 'comment' || t.type === 'episodeComment' || t.type === 'review'
          return (
            <div className={cl.report} key={`${t.type}:${t.id}`}>
              <div className={cl.rowMain}>
                <b>
                  {TARGET_TITLES[t.type as ReportTarget] ?? t.type} · {t.authorLogin || 'автора нет'}
                  {t.authorBanned && ' · заблокирован'}
                </b>
                <p className={cl.reportText}>{t.excerpt || 'Без текста'}</p>
                <small>
                  {t.reportsCount} жалоб(ы), последняя {formatDateTime(toTimestamp(t.lastReportAt))}:{' '}
                  {reasonsText(t.reasons)}
                </small>
                {t.aiNote && <small className={cl.aiNote}>ИИ: {t.aiNote}</small>}
                {link && (
                  <Link className={cl.reportLink} to={link}>
                    {t.type === 'community' ? 'Открыть сообщество' : 'Открыть профиль'}
                  </Link>
                )}
              </div>
              <div className={cl.reportActions}>
                <Btn disabled={resolving.loading} onClick={() => void decide(t.type, t.id, 'dismiss')}>
                  Отклонить
                </Btn>
                {removable && (
                  <Btn variant='danger' disabled={resolving.loading} onClick={() => void decide(t.type, t.id, 'remove')}>
                    Удалить
                  </Btn>
                )}
                {t.authorId > 0 && !t.authorBanned && (
                  <Btn
                    variant='danger'
                    disabled={resolving.loading}
                    onClick={() =>
                      onBan({ id: t.authorId, login: t.authorLogin, done: () => void decide(t.type, t.id, 'ban') })
                    }
                  >
                    Заблокировать автора
                  </Btn>
                )}
              </div>
            </div>
          )
        })}
      </div>
      <p className={cl.hint}>Текст личного сообщения виден здесь только потому, что участник диалога на него пожаловался.</p>
    </section>
  )
}

/** Действующие блокировки: снять досрочно. */
const BannedList = () => {
  const { data, loading, error, refetch } = useQuery(BANNED_USERS, { fetchPolicy: 'cache-and-network' })
  const [unban, unbanning] = useMutation(UNBAN_USER)
  const items = data?.bannedUsers ?? []
  return (
    <section className={cl.panel}>
      <FormError>{error?.message || unbanning.error?.message}</FormError>
      {!loading && items.length === 0 && <Empty>Заблокированных нет</Empty>}
      <div className={cl.rows}>
        {items.map((u) => (
          <div className={cl.report} key={u.id}>
            <div className={cl.rowMain}>
              <b>
                <Link to={`/profile/${u.id}`}>{u.login}</Link>
              </b>
              <small>
                с {formatDateTime(toTimestamp(u.bannedAt))}{' '}
                {u.bannedUntil ? `до ${formatDateTime(toTimestamp(u.bannedUntil))}` : 'навсегда'}
                {u.reason && ` · ${u.reason}`}
              </small>
            </div>
            <div className={cl.reportActions}>
              <Btn
                disabled={unbanning.loading}
                onClick={() => {
                  if (!window.confirm(`Разблокировать ${u.login}?`)) return
                  void unban({ variables: { userId: u.id } })
                    .then(() => refetch())
                    .catch(() => undefined)
                }}
              >
                Разблокировать
              </Btn>
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}
