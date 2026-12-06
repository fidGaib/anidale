import { FormSignin } from '@/features/auth'

import { AuthLayout } from '../layout'

export const Signin = () => {
  document.title = 'AniDale - Вход'
  return (
    <AuthLayout>
      <FormSignin />
    </AuthLayout>
  )
}
