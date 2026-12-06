import { useQuery } from '@apollo/client'
import { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'

import { LOGIN_METHODS } from '@/shared/graphql/documents/social'

/** Страницы, доступные без пароля: сам шаг, выход и документы о персональных данных. */
const ALLOWED = ['/set-password', '/signout', '/consent', '/privacy', '/terms', '/about']

/** Вошедший через соцсеть без пароля сначала задаёт пароль: остальные страницы ведут на /set-password. */
export const PasswordGate = ({ loggedIn, children }: { loggedIn: boolean; children: ReactNode }) => {
  const { pathname } = useLocation()
  const { data } = useQuery(LOGIN_METHODS, { skip: !loggedIn, fetchPolicy: 'cache-and-network' })
  if (loggedIn && data?.loginMethods.hasPassword === false && !ALLOWED.includes(pathname)) {
    return <Navigate to='/set-password' replace />
  }
  return <>{children}</>
}
