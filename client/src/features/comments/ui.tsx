import { useCallback, useEffect, useRef, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import { client } from '@/shared/api/apollo-client'
import { ADD_COMMENT, COMMENTS, COMMENT_REPLIES, EDIT_COMMENT, REMOVE_COMMENT } from '@/shared/graphql/documents/posts'
import { useSocket } from '@/shared/hooks/useSocket'
import ButtonUI from '@/shared/ui/button'

import { Comment, CommentInput } from './comment'
import {
  CommentItem,
  RawComment,
  addComment,
  removeComment,
  replaceComment,
  repliesLabel,
  toComment,
  withReplies,
} from './model'
import cl from './ui.module.css'

const PAGE_SIZE = 10
const REPLIES_PAGE = 20

const errorMessage = (error: unknown) => (error instanceof Error ? error.message : 'Что-то пошло не так')

/** Открытая форма ответа: в какой ветке и на какой комментарий. */
interface ReplyTarget {
  rootId: number
  commentId: number
  login: string
}

/**
 * Комментарии под постом: корневые новые сверху, под каждым — ветка ответов
 * («имя → имя», «Показать ещё N ответов»). Ответ, правка своего, удаление, обновление по сокету.
 */
export const PostComments = ({ postId, postOwnerId }: { postId: number; postOwnerId: number }) => {
  const myId = useRefreshStore((s) => s.refreshData.id)
  // Администратор удаляет любой комментарий (модерация)
  const isAdmin = useRefreshStore((s) => Boolean(s.refreshData.isAdmin))
  const { socket, isConnected } = useSocket()
  const [comments, setComments] = useState<CommentItem[]>([])
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(true)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const [text, setText] = useState('')
  const [reply, setReply] = useState<ReplyTarget | null>(null)
  const [replyText, setReplyText] = useState('')
  const [loadingThread, setLoadingThread] = useState<number | null>(null)
  const nextPage = useRef(0)
  // Сколько страниц ответов каждой ветки уже загружено
  const replyPages = useRef(new Map<number, number>())
  // Защита от гонок: ответы после размонтирования или смены поста игнорируются
  const alive = useRef(true)

  const loadPage = useCallback(
    async (page: number) => {
      setLoading(true)
      try {
        const { data } = await client.query({
          query: COMMENTS,
          variables: { postId, limit: PAGE_SIZE, page },
          fetchPolicy: 'network-only',
        })
        if (!alive.current) return
        const fetched = (data.getComments ?? []).map(toComment)
        nextPage.current = page + 1
        setHasMore(fetched.length === PAGE_SIZE)
        setComments((prev) => {
          const ids = new Set(prev.map((c) => c.id))
          return [...prev, ...fetched.filter((c) => !ids.has(c.id))]
        })
      } catch (e) {
        if (alive.current) setError(errorMessage(e))
      } finally {
        if (alive.current) setLoading(false)
      }
    },
    [postId],
  )

  useEffect(() => {
    alive.current = true
    nextPage.current = 0
    replyPages.current.clear()
    setComments([])
    setError('')
    setReply(null)
    void loadPage(0)
    return () => {
      alive.current = false
    }
  }, [loadPage])

  // Чужие комментарии, правки и удаления появляются без перезагрузки
  useEffect(() => {
    if (!socket || !isConnected) return
    const onNew = ({ comment }: { comment: RawComment }) => {
      if (comment.postId === postId) setComments((prev) => addComment(prev, toComment(comment)))
    }
    const onEdited = ({ comment }: { comment: RawComment }) => {
      if (comment.postId === postId) setComments((prev) => replaceComment(prev, toComment(comment)))
    }
    const onRemoved = ({ postId: pid, id, deleted }: { postId: number; id: number; deleted?: boolean }) => {
      if (pid === postId) setComments((prev) => removeComment(prev, id, !!deleted))
    }
    socket.on('newComment', onNew)
    socket.on('editedComment', onEdited)
    socket.on('removedComment', onRemoved)
    return () => {
      socket.off('newComment', onNew)
      socket.off('editedComment', onEdited)
      socket.off('removedComment', onRemoved)
    }
  }, [socket, isConnected, postId])

  const send = async (value: string, target: ReplyTarget | null) => {
    const clean = value.trim()
    if (!clean || sending) return false
    setSending(true)
    setError('')
    try {
      const { data } = await client.mutate({
        mutation: ADD_COMMENT,
        variables: { postId, text: clean, replyTo: target?.commentId ?? null },
      })
      if (data?.addComment) {
        const item = toComment(data.addComment)
        setComments((prev) => addComment(prev, item))
      }
      return true
    } catch (e) {
      setError(errorMessage(e))
      return false
    } finally {
      setSending(false)
    }
  }

  const sendRoot = async () => {
    if (await send(text, null)) setText('')
  }

  const sendReply = async () => {
    if (reply && (await send(replyText, reply))) {
      setReply(null)
      setReplyText('')
    }
  }

  const startReply = (root: CommentItem, comment: CommentItem) => {
    if (!comment.user) return
    // Поле ответа сразу начинается с имени адресата
    setReply({ rootId: root.id, commentId: comment.id, login: comment.user.login })
    setReplyText(`${comment.user.login}, `)
  }

  const save = async (id: number, value: string) => {
    setError('')
    try {
      const { data } = await client.mutate({ mutation: EDIT_COMMENT, variables: { id, text: value } })
      if (data?.editComment) {
        const item = toComment(data.editComment)
        setComments((prev) => replaceComment(prev, item))
      }
      return true
    } catch (e) {
      setError(errorMessage(e))
      return false
    }
  }

  const remove = async (id: number) => {
    setError('')
    try {
      await client.mutate({ mutation: REMOVE_COMMENT, variables: { id } })
      setComments((prev) => removeComment(prev, id))
      if (reply?.commentId === id) setReply(null)
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  const loadReplies = async (root: CommentItem) => {
    const page = replyPages.current.get(root.id) ?? 0
    setLoadingThread(root.id)
    try {
      const { data } = await client.query({
        query: COMMENT_REPLIES,
        variables: { commentId: root.id, limit: REPLIES_PAGE, page },
        fetchPolicy: 'network-only',
      })
      if (!alive.current) return
      replyPages.current.set(root.id, page + 1)
      const fetched = (data.getCommentReplies ?? []).map(toComment)
      setComments((prev) =>
        prev.map((c) => (c.id === root.id ? withReplies(c, fetched, fetched.length < REPLIES_PAGE) : c)),
      )
    } catch (e) {
      if (alive.current) setError(errorMessage(e))
    } finally {
      if (alive.current) setLoadingThread(null)
    }
  }

  const renderComment = (root: CommentItem, comment: CommentItem) => (
    <Comment
      key={comment.id}
      comment={comment}
      canReply={!!myId}
      canEdit={!!myId && comment.user?.id === myId}
      // Удалить можно свой комментарий или любой под своим постом
      canRemove={!!myId && (comment.user?.id === myId || postOwnerId === myId || isAdmin)}
      canReport={!!myId && !!comment.user && comment.user.id !== myId}
      onReply={() => startReply(root, comment)}
      onSave={(value) => save(comment.id, value)}
      onRemove={() => void remove(comment.id)}
    />
  )

  return (
    <div className={cl.wrapper}>
      {myId ? (
        <CommentInput
          value={text}
          onChange={setText}
          onSubmit={() => void sendRoot()}
          placeholder='Написать комментарий…'
          submitLabel='Отправить'
          busy={sending}
        />
      ) : (
        <p className={cl.hint}>Войдите, чтобы оставить комментарий</p>
      )}
      {error && <p className={cl.error}>{error}</p>}
      {comments.map((root) => {
        const hidden = root.repliesCount - root.replies.length
        return (
          <div key={root.id} className={cl.thread} data-testid='comment-thread'>
            {renderComment(root, root)}
            {(root.replies.length > 0 || hidden > 0 || reply?.rootId === root.id) && (
              <div className={cl.replies}>
                {root.replies.map((r) => renderComment(root, r))}
                {hidden > 0 && (
                  <button
                    type='button'
                    className={cl.showReplies}
                    disabled={loadingThread === root.id}
                    onClick={() => void loadReplies(root)}
                  >
                    {loadingThread === root.id ? 'Загрузка…' : `Показать ещё ${repliesLabel(hidden)}`}
                  </button>
                )}
                {reply?.rootId === root.id && (
                  <div className={cl.replyForm}>
                    <div className={cl.replyTo}>
                      Ответ для <b>{reply.login}</b>
                    </div>
                    <CommentInput
                      value={replyText}
                      onChange={setReplyText}
                      onSubmit={() => void sendReply()}
                      onCancel={() => setReply(null)}
                      placeholder='Ваш ответ…'
                      submitLabel='Ответить'
                      busy={sending}
                      autoFocus
                    />
                  </div>
                )}
              </div>
            )}
          </div>
        )
      })}
      {!loading && comments.length === 0 && !error && <p className={cl.hint}>Комментариев пока нет</p>}
      {loading && <p className={cl.hint}>Загрузка…</p>}
      {hasMore && !loading && (
        <div className={cl.more}>
          <ButtonUI onClick={() => void loadPage(nextPage.current)}>Показать ещё</ButtonUI>
        </div>
      )}
    </div>
  )
}
