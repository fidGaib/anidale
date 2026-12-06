import { FormSignup } from '@/features/auth'

import { AuthLayout } from '../layout'

export const Registration = () => {
  document.title = 'AniDale - Добро пожаловать!'
  return (
    <AuthLayout>
      <FormSignup />
    </AuthLayout>
  )
}
