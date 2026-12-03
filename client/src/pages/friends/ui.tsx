import { useMutation, useQuery } from '@apollo/client'
import { ReactNode, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'

import {
  FRIENDS_OVERVIEW,
  FRIENDS_PAGE,
  PEOPLE_PAGE,
  SUBSCRIBERS_PAGE,
  SUBSCRIPTIONS_PAGE,
} from '@/entities/friends/api'
import { FriendCard, FriendUser, Relation } from '@/entities/friends/ui'
import { useRefreshStore } from '@/entities/session'
import Content from '@/shared/content'
import { SUBSCRIBE, UNSUBSCRIBE } from '@/shared/graphql/documents/users'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import { MoreMenu } from './more-menu'
import cl from './ui.module.css'

const PAGE = 30
const ONLINE_REFRESH_MS = 60_000

type Section = 'friends' | 'subscribers' | 'outgoing' | 'all'
type FriendsFilter = 'all' | 'online'

const SEARCH_PLACEHOLDER: Record<Section, string> = {
  friends: 'Поиск друзей',
  subscribers: 'Поиск подписчиков',
  outgoing: 'Поиск по заявкам',
  all: 'Поиск людей по логину',
}

/** Отношение по умолчанию, если человека нет в списках обзора (там не больше 100 на список). */
const SECTION_RELATION: Record<Section, Relation> = {
  friends: 'FRIEND',
  subscribers: 'SUBSCRIBER',
  outgoing: 'SUBSCRIBED',
  all: 'NONE',
}

const Icon = ({ d }: { d: string }) => (
  <svg viewBox='0 0 24 24' width='20' height='20' aria-hidden className={cl.icon}>
    <path d={d} fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round' />
  </svg>
)

const ICONS = {
  friends: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-7 10v-1a6 6 0 0 1 12 0v1m3-10a3 3 0 1 0 0-6m5 16v-1a5 5 0 0 0-3.5-4.8',
  subscribers: 'M10 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-7 10v-1a6 6 0 0 1 9-5.2M19 14v6m-3-3h6',
  outgoing: 'M10 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-7 10v-1a6 6 0 0 1 9-5.2M15 18h7m-3-3 3 3-3 3',
  all: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.35-4.35',
  search: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.35-4.35',
  close: 'M6 6l12 12M18 6 6 18',
}

export const Friends = () => {
  const [refreshData] = useRefreshStore((state) => [state.refreshData])
  const id = refreshData.id ?? 0
  const navigate = useNavigate()

  useEffect(() => {
    document.title = `${refreshData.login} - Друзья`
  }, [refreshData.login])

  const [section, setSection] = useState<Section>('friends')
  const [filter, setFilter] = useState<FriendsFilter>('all')
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [done, setDone] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [actionId, setActionId] = useState<number | null>(null)
  const [actionError, setActionError] = useState('')
  // Отношение после нажатой кнопки — сразу из ответа сервера, не дожидаясь перезагрузки списков
  const [overrides, setOverrides] = useState<Record<number, Relation>>({})

  // Не дёргаем сервер на каждую букву
  useEffect(() => {
    const timer = setTimeout(() => setSearch(searchInput.trim()), 300)
    return () => clearTimeout(timer)
  }, [searchInput])

  useEffect(() => {
    setDone(false)
  }, [section, search, id])

  const overview = useQuery(FRIENDS_OVERVIEW, {
    variables: { id },
    skip: !id,
    // Списки обзора урезаны до 100 — в общий кеш их не пишем, чтобы не смешать со страницами списков
    fetchPolicy: 'no-cache',
    pollInterval: ONLINE_REFRESH_MS,
  })

  const friendsQuery = useQuery(FRIENDS_PAGE, {
    variables: { id, limit: PAGE, offset: 0 },
    skip: section !== 'friends' || !id,
    fetchPolicy: 'cache-and-network',
  })
  const subscribersQuery = useQuery(SUBSCRIBERS_PAGE, {
    variables: { id, limit: PAGE, offset: 0 },
    skip: section !== 'subscribers' || !id,
    fetchPolicy: 'cache-and-network',
  })
  const outgoingQuery = useQuery(SUBSCRIPTIONS_PAGE, {
    variables: { id, limit: PAGE, offset: 0 },
    skip: section !== 'outgoing' || !id,
    fetchPolicy: 'cache-and-network',
  })
  const allQuery = useQuery(PEOPLE_PAGE, {
    variables: { limit: PAGE, offset: 0, search: search || null },
    skip: section !== 'all',
    fetchPolicy: 'cache-and-network',
  })

  const [subscribe] = useMutation(SUBSCRIBE)
  const [unsubscribe] = useMutation(UNSUBSCRIBE)

  const sets = useMemo(() => {
    const data = overview.data
    return {
      friends: new Set(data?.friends.map((u) => u.id)),
      outgoing: new Set(data?.subscriptions.map((u) => u.id)),
      subscribers: new Set(data?.subscribers.map((u) => u.id)),
      online: new Set(data?.online.map((u) => u.id)),
    }
  }, [overview.data])
  const counts = overview.data?.getFriendState

  const active =
    section === 'friends'
      ? { users: friendsQuery.data?.getFriends, q: friendsQuery }
      : section === 'subscribers'
      ? { users: subscribersQuery.data?.getSubscribers, q: subscribersQuery }
      : section === 'outgoing'
      ? { users: outgoingQuery.data?.getSubscriptions, q: outgoingQuery }
      : { users: allQuery.data?.getUsers, q: allQuery }
  const loaded: FriendUser[] = active.users ?? []
  const loading = active.q.loading
  const error = active.q.error

  // В своих списках ищем среди загруженных сразу; «Все люди» ищет на сервере
  const needle = searchInput.trim().toLowerCase()
  let users = loaded
  if (section !== 'all' && needle) users = users.filter((u) => u.login.toLowerCase().includes(needle))
  if (section === 'friends' && filter === 'online') users = users.filter((u) => sets.online.has(u.id))

  const relationOf = (userId: number): Relation => {
    if (overrides[userId]) return overrides[userId]
    if (sets.friends.has(userId)) return 'FRIEND'
    if (sets.outgoing.has(userId)) return 'SUBSCRIBED'
    if (sets.subscribers.has(userId)) return 'SUBSCRIBER'
    return SECTION_RELATION[section]
  }

  const loadMore = async () => {
    setLoadingMore(true)
    const offset = loaded.length
    try {
      let got = 0
      if (section === 'friends') {
        const res = await friendsQuery.fetchMore({ variables: { id, limit: PAGE, offset } })
        got = res.data?.getFriends?.length ?? 0
      } else if (section === 'subscribers') {
        const res = await subscribersQuery.fetchMore({ variables: { id, limit: PAGE, offset } })
        got = res.data?.getSubscribers?.length ?? 0
      } else if (section === 'outgoing') {
        // У getSubscriptions нет склейки страниц в кеше — дописываем вручную
        const res = await outgoingQuery.fetchMore({
          variables: { id, limit: PAGE, offset },
          updateQuery: (prev, { fetchMoreResult }) => ({
            getSubscriptions: [...prev.getSubscriptions, ...fetchMoreResult.getSubscriptions],
          }),
        })
        got = res.data?.getSubscriptions?.length ?? 0
      } else {
        const res = await allQuery.fetchMore({ variables: { limit: PAGE, offset, search: search || null } })
        got = res.data?.getUsers?.length ?? 0
      }
      if (got < PAGE) setDone(true)
    } catch {
      setDone(true)
    } finally {
      setLoadingMore(false)
    }
  }

  const act = async (userId: number, kind: 'add' | 'remove') => {
    setActionId(userId)
    setActionError('')
    try {
      const res =
        kind === 'add'
          ? (await subscribe({ variables: { userId } })).data?.subscribe
          : (await unsubscribe({ variables: { userId } })).data?.unsubscribe
      if (res?.status) setOverrides((o) => ({ ...o, [userId]: res.status as Relation }))
      // Списки и счётчики меняются: друг уходит из «Моих друзей», заявка — из подписчиков
      await Promise.all([overview.refetch(), section !== 'all' ? active.q.refetch() : null])
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'Не получилось, попробуйте ещё раз')
    } finally {
      setActionId(null)
    }
  }

  const changeSection = (next: Section) => {
    setSection(next)
    setFilter('all')
    setActionError('')
  }

  const renderCard = (user: FriendUser) => {
    const isMe = user.id === id
    const online = sets.online.has(user.id)
    const relation = relationOf(user.id)
    const busy = actionId === user.id
    const about = user.status || user.city

    const subtitle: ReactNode = isMe ? (
      'Это вы'
    ) : online || about ? (
      <>
        {online && <span className={cl.onlineText}>в сети</span>}
        {online && about && ' · '}
        {about}
      </>
    ) : relation === 'SUBSCRIBER' ? (
      'Хочет добавить вас в друзья'
    ) : relation === 'SUBSCRIBED' ? (
      'Заявка отправлена'
    ) : null

    const write = !isMe && (
      <Link to={`/messages/${user.id}`} className={cl.link}>
        Написать сообщение
      </Link>
    )

    let actions: ReactNode = null
    let menu: ReactNode = null
    if (!isMe) {
      if (relation === 'FRIEND') {
        menu = (
          <MoreMenu
            label={`Действия с ${user.login}`}
            items={[
              { label: 'Открыть профиль', onClick: () => navigate(`/profile/${user.id}`) },
              { label: 'Удалить из друзей', danger: true, disabled: busy, onClick: () => act(user.id, 'remove') },
            ]}
          />
        )
      } else if (relation === 'SUBSCRIBED') {
        actions = (
          <Btn disabled={busy} onClick={() => act(user.id, 'remove')}>
            Отменить заявку
          </Btn>
        )
      } else {
        actions = (
          <Btn variant='primary' disabled={busy} onClick={() => act(user.id, 'add')}>
            Добавить в друзья
          </Btn>
        )
      }
    }

    return (
      <FriendCard
        key={user.id}
        user={user}
        online={online}
        subtitle={subtitle}
        links={write}
        actions={actions}
        menu={menu}
      />
    )
  }

  const nav: { id: Section; title: string; count?: number }[] = [
    { id: 'friends', title: 'Мои друзья', count: counts?.friendsCount },
    { id: 'subscribers', title: 'Подписчики', count: counts?.subscribersCount },
    { id: 'outgoing', title: 'Исходящие заявки', count: counts?.subscriptionsCount },
    { id: 'all', title: 'Все люди' },
  ]

  const heading: Record<Section, string> = {
    friends: 'Все друзья',
    subscribers: 'Подписчики',
    outgoing: 'Исходящие заявки',
    all: 'Все люди',
  }
  const headingCount: Record<Section, number | undefined> = {
    friends: counts?.friendsCount,
    subscribers: counts?.subscribersCount,
    outgoing: counts?.subscriptionsCount,
    all: undefined,
  }

  const empty = needle
    ? section === 'all'
      ? 'Никого не нашли'
      : 'Здесь никого с таким логином'
    : section === 'friends'
    ? filter === 'online'
      ? 'Сейчас никого из друзей нет в сети'
      : 'У вас пока нет друзей'
    : section === 'subscribers'
    ? 'Подписчиков пока нет'
    : section === 'outgoing'
    ? 'Исходящих заявок нет'
    : 'Пользователей пока нет'

  return (
    <Content className={cl.content}>
      <div className={cl.layout}>
        <section className={`playground ${cl.main}`}>
          <div className={cl.head} role='tablist'>
            <button
              type='button'
              role='tab'
              aria-selected={filter === 'all'}
              className={`${cl.headTab} ${filter === 'all' ? cl.headTabActive : ''}`}
              onClick={() => setFilter('all')}
            >
              {heading[section]}
              {headingCount[section] !== undefined && <span className={cl.count}>{headingCount[section]}</span>}
            </button>
            {section === 'friends' && (
              <button
                type='button'
                role='tab'
                aria-selected={filter === 'online'}
                className={`${cl.headTab} ${filter === 'online' ? cl.headTabActive : ''}`}
                onClick={() => setFilter('online')}
              >
                Друзья в сети
                <span className={cl.count}>{overview.data?.online.length ?? 0}</span>
              </button>
            )}
          </div>

          <label className={cl.search}>
            <Icon d={ICONS.search} />
            <input
              type='text'
              placeholder={SEARCH_PLACEHOLDER[section]}
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
            />
            {searchInput && (
              <button type='button' className={cl.clear} aria-label='Очистить поиск' onClick={() => setSearchInput('')}>
                <Icon d={ICONS.close} />
              </button>
            )}
          </label>

          <FormError>{error?.message || actionError}</FormError>

          {loading && loaded.length === 0 ? (
            <p className={cl.empty}>Загрузка…</p>
          ) : users.length === 0 ? (
            <p className={cl.empty}>{empty}</p>
          ) : (
            <ul className={cl.list}>{users.map(renderCard)}</ul>
          )}

          {section !== 'all' && needle && (
            <button type='button' className={cl.searchAll} onClick={() => changeSection('all')}>
              Искать «{searchInput.trim()}» среди всех людей
            </button>
          )}

          {loaded.length >= PAGE && !done && !(section === 'friends' && filter === 'online') && (
            <Btn block onClick={loadMore} disabled={loadingMore}>
              {loadingMore ? 'Загрузка…' : 'Показать ещё'}
            </Btn>
          )}
        </section>

        <aside className={cl.aside}>
          <nav className={`playground ${cl.nav}`} aria-label='Разделы друзей'>
            {nav.map((item) => (
              <button
                key={item.id}
                type='button'
                aria-current={section === item.id ? 'page' : undefined}
                className={`${cl.navItem} ${section === item.id ? cl.navItemActive : ''}`}
                onClick={() => changeSection(item.id)}
              >
                <Icon d={ICONS[item.id]} />
                <span className={cl.navTitle}>{item.title}</span>
                {!!item.count && <span className={cl.navCount}>{item.count}</span>}
              </button>
            ))}
          </nav>
        </aside>
      </div>
    </Content>
  )
}
