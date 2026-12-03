import { useMutation, useQuery } from '@apollo/client'
import { useEffect, useRef, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import Content from '@/shared/content'
import { COMMUNITIES, JOIN_COMMUNITY, LEAVE_COMMUNITY, USER_COMMUNITIES } from '@/shared/graphql/documents/communities'
import { Btn } from '@/shared/ui/btn'
import { Empty, FormError } from '@/shared/ui/notice'
import { CreateCommunityDialog } from '@/widgets/community'

import { CommunityCard, CommunityCardData } from './card'
import cl from './ui.module.css'

const PAGE = 30
/** Сколько сообществ «Управления» считаем для счётчика: больше сервер за раз не отдаёт. */
const MANAGED_CAP = 100

type Tab = 'mine' | 'managed' | 'all'

const formatCount = (count: number, cap = Infinity) => (count >= cap ? `${cap - 1}+` : String(count))

/** Список сообществ в духе «мои / управление / поиск»: счётчики, поиск, подписка, заявки и создание. */
export const Communities = () => {
  document.title = 'AniDale - Сообщества'
  const myId = useRefreshStore((state) => state.refreshData.id) ?? 0
  const [tab, setTab] = useState<Tab>('mine')
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [done, setDone] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [creating, setCreating] = useState(false)
  const [actionId, setActionId] = useState<number | null>(null)
  // Заявки, поданные на этой странице: в списке закрытых сообществ сервер их не отдаёт
  const [requested, setRequested] = useState<number[]>([])
  const searchRef = useRef<HTMLInputElement>(null)

  // Не дёргаем сервер на каждую букву
  useEffect(() => {
    const timer = setTimeout(() => setSearch(searchInput.trim()), 300)
    return () => clearTimeout(timer)
  }, [searchInput])

  useEffect(() => {
    setDone(false)
  }, [tab, search])

  const { data, loading, error, fetchMore, refetch } = useQuery(COMMUNITIES, {
    variables: { search: search || null, filter: tab, limit: PAGE, offset: 0 },
    fetchPolicy: 'cache-and-network',
  })
  // Счётчики вкладок
  const mineCount = useQuery(USER_COMMUNITIES, {
    variables: { userId: myId, limit: 1 },
    skip: !myId,
    fetchPolicy: 'cache-and-network',
  })
  const managed = useQuery(COMMUNITIES, {
    variables: { search: null, filter: 'managed', limit: MANAGED_CAP, offset: 0 },
    skip: !myId,
    fetchPolicy: 'cache-and-network',
  })
  const [join] = useMutation(JOIN_COMMUNITY)
  const [leave] = useMutation(LEAVE_COMMUNITY)
  const rows: CommunityCardData[] = data?.getCommunities ?? []

  const counts: Record<Tab, string | null> = {
    mine: mineCount.data ? formatCount(mineCount.data.getUserCommunities.total) : null,
    managed: managed.data ? formatCount(managed.data.getCommunities.length, MANAGED_CAP) : null,
    all: null,
  }
  const tabs: { id: Tab; title: string; more?: string }[] = [
    { id: 'mine', title: 'Мои сообщества' },
    { id: 'managed', title: 'Управление' },
    { id: 'all', title: 'Поиск', more: ' сообществ' },
  ]

  const loadMore = async () => {
    setLoadingMore(true)
    try {
      const res = await fetchMore({
        variables: { offset: rows.length },
        // Для getCommunities в кеше нет склейки страниц: дописываем следующую страницу сами
        updateQuery: (prev, { fetchMoreResult }) => ({
          getCommunities: [...prev.getCommunities, ...fetchMoreResult.getCommunities],
        }),
      })
      if ((res.data?.getCommunities?.length ?? 0) < PAGE) setDone(true)
    } catch {
      setDone(true)
    } finally {
      setLoadingMore(false)
    }
  }

  const refreshCounts = () => {
    void mineCount.refetch()
    void managed.refetch()
  }

  const joinCommunity = async (community: CommunityCardData) => {
    setActionId(community.id)
    try {
      const res = await join({ variables: { id: community.id } })
      if (res.data?.joinCommunity.hasRequested) setRequested((all) => [...all, community.id])
      if (tab === 'mine') await refetch()
      refreshCounts()
    } catch {
      // Текст ошибки не нужен: кнопка просто вернётся в прежнее состояние
    } finally {
      setActionId(null)
    }
  }

  const leaveCommunity = async (community: CommunityCardData) => {
    setActionId(community.id)
    try {
      await leave({ variables: { id: community.id } })
      // «Мои» и «Управление» после выхода меняются, «Поиск» обновит кэш
      if (tab !== 'all') await refetch()
      refreshCounts()
    } catch {
      // см. выше
    } finally {
      setActionId(null)
    }
  }

  const empty = search
    ? 'По вашему запросу ничего не нашлось'
    : tab === 'mine'
    ? 'Вы пока не состоите ни в одном сообществе. Найдите его во вкладке «Поиск сообществ» или создайте своё'
    : tab === 'managed'
    ? 'Вы пока ничем не управляете'
    : 'Сообществ пока нет'

  return (
    <Content className={cl.content}>
      <section className={`playground ${cl.panel}`}>
        <header className={cl.header}>
          <h1 className={cl.title}>
            Сообщества
            {counts.mine && <span className={cl.total}>{counts.mine}</span>}
          </h1>
          <Btn
            variant='primary'
            className={cl.create}
            aria-label='Создать сообщество'
            onClick={() => setCreating(true)}
          >
            <span aria-hidden='true'>＋</span>
            Создать сообщество
          </Btn>
        </header>

        <nav className={cl.tabs} role='tablist'>
          {tabs.map((item) => (
            <button
              key={item.id}
              type='button'
              role='tab'
              aria-selected={tab === item.id}
              className={`${cl.tab} ${tab === item.id ? cl.active : ''}`}
              onClick={() => setTab(item.id)}
            >
              <span>
                {item.title}
                {item.more && <span className={cl.long}>{item.more}</span>}
              </span>
              {counts[item.id] && <span className={cl.count}>{counts[item.id]}</span>}
            </button>
          ))}
        </nav>

        <div className={cl.search}>
          <svg className={cl.searchIcon} viewBox='0 0 24 24' aria-hidden='true'>
            <circle cx='11' cy='11' r='6.5' fill='none' stroke='currentColor' strokeWidth='2' />
            <path d='m16 16 4.5 4.5' stroke='currentColor' strokeWidth='2' strokeLinecap='round' />
          </svg>
          <input
            ref={searchRef}
            type='search'
            className={cl.searchInput}
            placeholder='Поиск сообществ'
            aria-label='Поиск сообществ'
            value={searchInput}
            onChange={(e) => {
              setSearchInput(e.target.value)
              // Поиск ищет среди всех сообществ
              if (tab !== 'all') setTab('all')
            }}
          />
          {searchInput && (
            <button
              type='button'
              className={cl.clear}
              aria-label='Очистить поиск'
              onClick={() => {
                setSearchInput('')
                searchRef.current?.focus()
              }}
            >
              ×
            </button>
          )}
        </div>

        {search && tab === 'all' && !loading && rows.length > 0 && (
          <p className={cl.found}>
            Найдено: {rows.length}
            {rows.length >= PAGE && !done ? '+' : ''}
          </p>
        )}

        <FormError>{error?.message}</FormError>
        {loading && rows.length === 0 && <Empty>Загрузка…</Empty>}
        {!loading && rows.length === 0 && !error && <Empty>{empty}</Empty>}
        {rows.length > 0 && (
          <ul className={cl.list}>
            {rows.map((community) => (
              <CommunityCard
                key={community.id}
                community={community}
                requested={requested.includes(community.id)}
                busy={actionId === community.id}
                onJoin={() => void joinCommunity(community)}
                onLeave={() => void leaveCommunity(community)}
              />
            ))}
          </ul>
        )}
        {rows.length >= PAGE && !done && (
          <Btn block className={cl.more} onClick={() => void loadMore()} disabled={loadingMore}>
            {loadingMore ? 'Загрузка…' : 'Показать ещё'}
          </Btn>
        )}
      </section>
      {creating && <CreateCommunityDialog onClose={() => setCreating(false)} />}
    </Content>
  )
}
