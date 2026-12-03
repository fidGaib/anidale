import { useMutation } from '@apollo/client'
import { useEffect, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import { RETRACT_POLL_VOTE, VOTE_POLL } from '@/shared/graphql/documents/polls'
import { useSocket } from '@/shared/hooks/useSocket'
import { formatDateTime } from '@/shared/lib/time'
import { Btn } from '@/shared/ui/btn'

import { PostPoll, RawPoll, isClosed, percent, toPoll, usePolls, votersLabel } from './model'
import cl from './ui.module.css'
import { VotersDialog } from './voters-dialog'

/**
 * Опрос в записи: до голосования — кнопки вариантов (или галочки при нескольких ответах),
 * после голосования или окончания — полосы с процентами. Итоги других приходят по сокету.
 */
export const PollCard = ({ poll: initial }: { poll?: PostPoll | null }) => {
  const stored = usePolls((s) => (initial ? s.polls[initial.id] : undefined))
  const put = usePolls((s) => s.put)
  const results = usePolls((s) => s.results)
  const { socket, isConnected } = useSocket()
  const signedIn = !!useRefreshStore((s) => s.refreshData.id)
  const [picked, setPicked] = useState<number[]>([])
  const [error, setError] = useState('')
  const [votersOf, setVotersOf] = useState<{ id: number; text: string } | null>(null)
  const [vote, { loading: voting }] = useMutation(VOTE_POLL)
  const [retract, { loading: retracting }] = useMutation(RETRACT_POLL_VOTE)

  // Данные с сервера (загрузка ленты, окна записи) — самые свежие
  useEffect(() => {
    if (initial) put(initial)
  }, [initial, put])

  useEffect(() => {
    if (!socket || !isConnected || !initial) return
    const onResults = ({ poll }: { poll: RawPoll }) => {
      const next = toPoll(poll)
      if (next && next.id === initial.id) results(next)
    }
    socket.on('pollResults', onResults)
    return () => {
      socket.off('pollResults', onResults)
    }
  }, [socket, isConnected, initial, results])

  const poll = stored ?? initial
  if (!poll) return null

  const closed = isClosed(poll)
  const voted = poll.myVotes.length > 0
  const showResults = voted || closed || !signedIn
  const busy = voting || retracting

  const send = async (optionIds: number[]) => {
    if (!optionIds.length || busy) return
    setError('')
    try {
      const { data } = await vote({ variables: { pollId: poll.id, optionIds } })
      const next = toPoll(data?.votePoll)
      if (next) put(next)
      setPicked([])
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось проголосовать')
    }
  }

  const cancel = async () => {
    setError('')
    try {
      const { data } = await retract({ variables: { pollId: poll.id } })
      const next = toPoll(data?.retractPollVote)
      if (next) put(next)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось отменить голос')
    }
  }

  const kind = [poll.anonymous ? 'Анонимный опрос' : 'Публичный опрос', poll.multiple ? 'несколько ответов' : '']
    .filter(Boolean)
    .join(' · ')

  return (
    <div className={cl.poll} data-testid='poll'>
      <div className={cl.kind}>{kind}</div>
      <div className={cl.question}>{poll.question}</div>

      <div className={cl.options}>
        {poll.options.map((option) => {
          if (!showResults) {
            if (poll.multiple) {
              const on = picked.includes(option.id)
              return (
                <label key={option.id} className={`${cl.choice} ${on ? cl.choiceOn : ''}`}>
                  <input
                    type='checkbox'
                    checked={on}
                    disabled={busy}
                    onChange={() =>
                      setPicked((list) => (on ? list.filter((id) => id !== option.id) : [...list, option.id]))
                    }
                  />
                  <span>{option.text}</span>
                </label>
              )
            }
            return (
              <button
                key={option.id}
                type='button'
                className={cl.choice}
                disabled={busy}
                onClick={() => void send([option.id])}
              >
                {option.text}
              </button>
            )
          }
          const share = percent(option.votes, poll.votersCount)
          const mine = poll.myVotes.includes(option.id)
          const canList = !poll.anonymous && option.votes > 0
          return (
            <button
              key={option.id}
              type='button'
              className={`${cl.result} ${mine ? cl.resultMine : ''} ${canList ? cl.resultLink : ''}`}
              disabled={!canList}
              title={canList ? 'Кто проголосовал' : undefined}
              onClick={() => canList && setVotersOf({ id: option.id, text: option.text })}
            >
              <span className={cl.bar} style={{ width: `${share}%` }} />
              <span className={cl.resultText}>
                {option.text}
                {mine && <span className={cl.check} aria-label='Ваш выбор'> ✓</span>}
              </span>
              <span className={cl.resultCount}>
                <b>{share}%</b> <small>{option.votes}</small>
              </span>
            </button>
          )
        })}
      </div>

      {!showResults && poll.multiple && (
        <Btn variant='primary' disabled={!picked.length || busy} onClick={() => void send(picked)}>
          Проголосовать
        </Btn>
      )}

      <div className={cl.footer}>
        <span>{votersLabel(poll.votersCount)}</span>
        <span>
          {closed ? 'Опрос завершён' : poll.endsAt ? `До ${formatDateTime(poll.endsAt)}` : ''}
          {!signedIn && !closed ? 'Войдите, чтобы проголосовать' : ''}
        </span>
        {voted && !closed && (
          <Btn variant='ghost' className={cl.retract} disabled={busy} onClick={() => void cancel()}>
            Отменить голос
          </Btn>
        )}
      </div>
      {error && <div className={cl.error}>{error}</div>}
      {votersOf && <VotersDialog option={votersOf} onClose={() => setVotersOf(null)} />}
    </div>
  )
}
