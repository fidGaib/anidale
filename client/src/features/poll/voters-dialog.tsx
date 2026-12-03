import { useQuery } from '@apollo/client'
import { Link } from 'react-router-dom'

import { POLL_VOTERS } from '@/shared/graphql/documents/polls'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { Dialog } from '@/shared/ui/dialog'

import cl from './ui.module.css'

const Voter = ({ user }: { user: { id?: number | null; login?: string | null; avatar?: string | null } }) => {
  const avatar = useSrcAvatar(user.avatar ?? '')
  return (
    <Link to={`/profile/${user.id}`} className={cl.voter}>
      <ImageLoading className={cl.voterAvatar} src={avatar} />
      <span>{user.login}</span>
    </Link>
  )
}

/** Кто голосовал за вариант открытого опроса. */
export const VotersDialog = ({ option, onClose }: { option: { id: number; text: string }; onClose: () => void }) => {
  const { data, loading, error } = useQuery(POLL_VOTERS, {
    variables: { optionId: option.id, limit: 50 },
    fetchPolicy: 'network-only',
  })
  const voters = data?.pollVoters ?? []
  return (
    <Dialog title={option.text} width={380} onClose={onClose}>
      <div className={cl.voters} data-testid='poll-voters'>
        {loading && <span className={cl.muted}>Загрузка…</span>}
        {error && <span className={cl.error}>{error.message}</span>}
        {!loading && !error && voters.length === 0 && <span className={cl.muted}>Никто не голосовал</span>}
        {voters.map((user, i) => (
          <Voter key={user.id ?? i} user={user} />
        ))}
      </div>
    </Dialog>
  )
}
