import { useMutation } from '@apollo/client'
import { useContext, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'

import { SocketContext } from '@/shared/lib/socket-context'
import { useRefreshStore } from '@/entities/session'
import { usePlayerStore } from '@/entities/player'
import { CREATE_WATCH_PARTY, JOIN_WATCH_PARTY, LEAVE_WATCH_PARTY, SYNC_WATCH_PARTY } from '@/shared/graphql/documents/anime'
import type { WatchPartyFieldsFragment } from '@/shared/graphql/gql/graphql'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { toTimestamp } from '@/shared/lib/time'

import cl from './ui.module.css'

/** Расхождение, после которого подтягиваем позицию к комнате (секунды). */
const DRIFT = 1.5

interface Props {
  releaseId: number
  episodeId: number
  /** Код комнаты из ссылки (?party=); пусто — не в комнате. */
  code: string
  setCode: (code: string) => void
  /** Комната перешла на другую серию. */
  openEpisode: (episodeId: number) => void
}

interface PartyEvent {
  party: { Code?: string; code?: string } & Record<string, unknown>
  by: number
  action: 'sync' | 'join' | 'leave' | 'close'
}

/** Сервер шлёт событие с полями модели Go (Code, EpisodeID…), запрос — в camelCase. Приводим к одному виду. */
const normalize = (raw: Record<string, unknown>): Pick<
  WatchPartyFieldsFragment,
  'code' | 'episodeId' | 'position' | 'paused' | 'updatedAt'
> & { members: { id: number; login: string; avatar: string }[]; host: { id: number; login: string } } => {
  const get = (a: string, b: string) => (raw[a] ?? raw[b]) as never
  const members = (get('members', 'Members') ?? []) as Record<string, unknown>[]
  const host = (get('host', 'Host') ?? {}) as Record<string, unknown>
  return {
    code: get('code', 'Code'),
    episodeId: get('episodeId', 'EpisodeID'),
    position: get('position', 'Position'),
    paused: get('paused', 'Paused'),
    updatedAt: get('updatedAt', 'UpdatedAt'),
    members: members.map((m) => ({
      id: (m.id ?? m.ID) as number,
      login: (m.login ?? m.Login) as string,
      avatar: (m.avatar ?? m.Avatar) as string,
    })),
    host: { id: (host.id ?? host.ID) as number, login: (host.login ?? host.Login) as string },
  }
}

type Party = ReturnType<typeof normalize>

/**
 * Совместный просмотр. Любой участник ставит паузу, перематывает или меняет серию — остальные
 * получают событие по сокету и подстраивают плеер. Свои изменения отправляем мутацией.
 */
export const WatchPartyPanel = ({ releaseId, episodeId, code, setCode, openEpisode }: Props) => {
  const userId = useRefreshStore((store) => store.refreshData.id)
  const { socket } = useContext(SocketContext)
  const [party, setParty] = useState<Party | null>(null)
  const [notice, setNotice] = useState('')
  const [copied, setCopied] = useState(false)
  // Пока применяем чужое событие, свои изменения плеера не отправляем обратно
  const applying = useRef(false)
  const episodeRef = useRef(episodeId)
  episodeRef.current = episodeId

  const [create, creating] = useMutation(CREATE_WATCH_PARTY)
  const [join] = useMutation(JOIN_WATCH_PARTY)
  const [leave] = useMutation(LEAVE_WATCH_PARTY)
  const [sync] = useMutation(SYNC_WATCH_PARTY)

  /** Подогнать плеер под состояние комнаты. */
  const apply = (state: Party) => {
    if (state.episodeId !== episodeRef.current) {
      openEpisode(state.episodeId)
      return
    }
    applying.current = true
    const elapsed = state.paused ? 0 : Math.max(0, (Date.now() - toTimestamp(state.updatedAt)) / 1000)
    const target = state.position + elapsed
    const player = usePlayerStore.getState()
    if (Math.abs(player.playedSeconds - target) > DRIFT) player.seek(target, false)
    player.setPlaying(!state.paused)
    window.setTimeout(() => {
      applying.current = false
    }, 400)
  }

  // Вход по ссылке
  useEffect(() => {
    if (!code || !userId) return
    let alive = true
    join({ variables: { code } })
      .then(({ data }) => {
        if (!alive || !data) return
        const state = normalize(data.joinWatchParty as unknown as Record<string, unknown>)
        setParty(state)
        apply(state)
      })
      .catch((error: Error) => {
        if (!alive) return
        setNotice(error.message)
        setCode('')
      })
    return () => {
      alive = false
    }
  }, [code, userId])

  // События комнаты от других участников
  useEffect(() => {
    if (!socket || !code) return
    const onEvent = (data: unknown) => {
      const event = data as PartyEvent
      const state = normalize(event.party)
      if (state.code !== code) return
      if (event.action === 'close') {
        setParty(null)
        setCode('')
        setNotice(`${state.host.login} закрыл(а) комнату`)
        return
      }
      setParty(state)
      if (event.action === 'sync') apply(state)
    }
    socket.on('watchParty', onEvent)
    return () => {
      socket.off('watchParty', onEvent)
    }
  }, [socket, code])

  // Свои пауза, воспроизведение и перемотка — в комнату
  useEffect(() => {
    if (!party) return
    let timer = 0
    const send = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        const player = usePlayerStore.getState()
        void sync({
          variables: { code: party.code, episodeId: episodeRef.current, position: player.playedSeconds, paused: !player.playing },
        }).catch(() => {
          // Комната могла закрыться — об этом придёт событие
        })
      }, 150)
    }
    const unsubscribe = usePlayerStore.subscribe((state, prev) => {
      if (applying.current) return
      if (state.playing !== prev.playing || state.seekVersion !== prev.seekVersion) send()
    })
    return () => {
      unsubscribe()
      window.clearTimeout(timer)
    }
  }, [party, sync])

  // Сменили серию у себя — комната переходит на неё
  const lastEpisode = useRef(episodeId)
  useEffect(() => {
    if (!party || lastEpisode.current === episodeId) return
    lastEpisode.current = episodeId
    if (party.episodeId === episodeId) return
    void sync({ variables: { code: party.code, episodeId, position: 0, paused: false } })
    setParty({ ...party, episodeId, position: 0 })
  }, [episodeId, party, sync])

  if (!userId) {
    return (
      <div className={cl.panel}>
        <span className={cl.label}>Смотреть вместе</span>
        <span className={cl.hint}>
          <Link to='/signin'>Войдите</Link>, чтобы смотреть серию синхронно с друзьями
        </span>
      </div>
    )
  }

  const invite = party ? `${window.location.origin}/watch/${releaseId}?episode=${party.episodeId}&party=${party.code}` : ''

  return (
    <div className={cl.panel}>
      <span className={cl.label}>Смотреть вместе</span>
      {party ? (
        <>
          <div className={cl.members} aria-label='Участники'>
            {party.members.map((m) => (
              <Member key={m.id} login={m.login} avatar={m.avatar} host={m.id === party.host.id} />
            ))}
          </div>
          <code className={cl.code} title='Код комнаты'>
            {party.code}
          </code>
          <button
            type='button'
            className={cl.button}
            onClick={() => {
              void navigator.clipboard?.writeText(invite).then(() => {
                setCopied(true)
                window.setTimeout(() => setCopied(false), 2000)
              })
            }}
          >
            {copied ? 'Ссылка скопирована' : 'Пригласить'}
          </button>
          <button
            type='button'
            className={`${cl.button} ${cl.ghost}`}
            onClick={() => {
              void leave({ variables: { code: party.code } }).finally(() => {
                setParty(null)
                setCode('')
              })
            }}
          >
            {party.host.id === userId ? 'Закрыть комнату' : 'Выйти'}
          </button>
        </>
      ) : (
        <>
          <span className={cl.hint}>Пауза и перемотка — одновременно у всех участников</span>
          <button
            type='button'
            className={cl.button}
            disabled={creating.loading}
            onClick={() => {
              setNotice('')
              void create({ variables: { releaseId, episodeId } }).then(({ data }) => {
                if (!data) return
                const state = normalize(data.createWatchParty as unknown as Record<string, unknown>)
                setParty(state)
                setCode(state.code)
              })
            }}
          >
            Создать комнату
          </button>
        </>
      )}
      {(notice || creating.error) && <span className={cl.notice}>{notice || creating.error?.message}</span>}
    </div>
  )
}

const Member = ({ login, avatar, host }: { login: string; avatar: string; host: boolean }) => {
  const src = useSrcAvatar(avatar, 480)
  return (
    <span className={`${cl.member} ${host ? cl.host : ''}`} title={host ? `${login} — ведущий` : login}>
      {src ? <img src={src} alt={login} /> : login.slice(0, 1)}
    </span>
  )
}
