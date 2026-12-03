import { useMutation, useQuery } from '@apollo/client'
import { useEffect, useState } from 'react'

import { BLOCK_USER, PROFILE_ACCESS, UNBLOCK_USER } from '@/shared/graphql/documents/privacy'

export interface ProfileAccessState {
  /** Владелец добавил вас в чёрный список. */
  blocked: boolean
  /** Вы добавили владельца в чёрный список. */
  blockedByMe: boolean
  canView: boolean
  canMessage: boolean
  canBefriend: boolean
}

/** Пока ответа нет — всё разрешено: страница не мигает заглушкой, а запреты всё равно проверяет сервер. */
const OPEN: ProfileAccessState = {
  blocked: false,
  blockedByMe: false,
  canView: true,
  canMessage: true,
  canBefriend: true,
}

/**
 * Что можно на чужой странице (чёрный список и приватность) и кнопки «Заблокировать» / «Разблокировать».
 * Свой профиль — всё можно, запрос не нужен.
 */
export const useProfileAccess = (userId: number, isOwn: boolean) => {
  const { data } = useQuery(PROFILE_ACCESS, {
    variables: { id: userId },
    skip: !userId || isOwn,
    fetchPolicy: 'network-only',
  })
  const [local, setLocal] = useState<ProfileAccessState | null>(null)
  const [blockUser, blockResult] = useMutation(BLOCK_USER)
  const [unblockUser, unblockResult] = useMutation(UNBLOCK_USER)

  useEffect(() => {
    setLocal(null)
  }, [userId])

  const state: ProfileAccessState = isOwn ? OPEN : local ?? data?.getProfileAccess ?? OPEN

  const block = async () => {
    try {
      const res = await blockUser({ variables: { userId } })
      if (res.data?.blockUser) setLocal(res.data.blockUser)
      return true
    } catch {
      return false
    }
  }
  const unblock = async () => {
    try {
      const res = await unblockUser({ variables: { userId } })
      if (res.data?.unblockUser) setLocal(res.data.unblockUser)
      return true
    } catch {
      return false
    }
  }

  return {
    ...state,
    block,
    unblock,
    loading: blockResult.loading || unblockResult.loading,
    error: blockResult.error || unblockResult.error,
  }
}
