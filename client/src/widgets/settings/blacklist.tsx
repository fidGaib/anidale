import { useMutation, useQuery } from '@apollo/client'
import { useState } from 'react'
import { Link } from 'react-router-dom'

import { BLACKLIST, UNBLOCK_USER } from '@/shared/graphql/documents/privacy'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import pcl from './privacy.module.css'
import { SectionCard } from './row'
import cl from './ui.module.css'

type Blocked = { id: number; login: string; avatar: string }

const BlockedRow = ({ user, onUnblock, busy }: { user: Blocked; onUnblock: () => void; busy: boolean }) => {
  const avatar = useSrcAvatar(user.avatar ?? '')
  return (
    <div className={cl.row} data-testid='blacklist-row'>
      <Link to={`/profile/${user.id}`} className={pcl.person}>
        {avatar ? <img src={avatar} alt='' /> : <span className={pcl.placeholder} />}
        <span>{user.login}</span>
      </Link>
      <Btn
        variant='ghost'
        className={cl.editBtn}
        onClick={onUnblock}
        disabled={busy}
        aria-label={`Разблокировать ${user.login}`}
      >
        Разблокировать
      </Btn>
    </div>
  )
}

/**
 * Раздел «Чёрный список»: кого вы заблокировали. Заблокированные не пишут вам, не комментируют
 * и не лайкают записи, не добавляют в друзья и видят вместо страницы «Пользователь ограничил доступ».
 */
export const BlacklistSection = () => {
  const { data, loading } = useQuery(BLACKLIST, { variables: { limit: 100 }, fetchPolicy: 'network-only' })
  const [removed, setRemoved] = useState<number[]>([])
  const [unblock, { loading: busy, error }] = useMutation(UNBLOCK_USER)
  const list = (data?.getBlacklist ?? []).filter((u) => !removed.includes(u.id))

  const remove = async (id: number) => {
    try {
      await unblock({ variables: { userId: id } })
      setRemoved((ids) => [...ids, id])
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  return (
    <SectionCard
      title='Чёрный список'
      note='Люди из списка не могут писать вам, комментировать и лайкать ваши записи, добавлять вас в друзья и смотреть вашу страницу. Заблокировать — в меню «⋯» на странице человека.'
    >
      {loading && !data ? (
        <div className={cl.row}>
          <span className={cl.muted}>Загрузка…</span>
        </div>
      ) : list.length === 0 ? (
        <div className={cl.row}>
          <span className={cl.muted}>Список пуст</span>
        </div>
      ) : (
        list.map((user) => <BlockedRow key={user.id} user={user} busy={busy} onUnblock={() => void remove(user.id)} />)
      )}
      {error && (
        <div className={cl.row}>
          <FormError>{error.message}</FormError>
        </div>
      )}
    </SectionCard>
  )
}
