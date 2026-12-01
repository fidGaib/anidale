import { FormSignin } from '@/features/auth'
import Content from '@/shared/content'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'

import cl from '../signup/ui.module.css'

export const Signin = () => {
  document.title = 'AniDale - Вход'
  return (
    <Content id={cl.content}>
      <div className={`playground ${cl.wrapLogin}`}>
        <div className={cl.conteiner} id={cl.preview}>
          <ImageLoading
            src='/auth-hero.svg'
            alt='anidale'
          />
        </div>
        <FormSignin />
      </div>
    </Content>
  )
}
