import { FormSignup } from '@/features/auth'
import Content from '@/shared/content'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'

import cl from './ui.module.css'

export const Registration = () => {
  document.title = 'AniDale - Добро пожаловать!'
  return (
    <Content id={cl.content}>
      <div className={`playground ${cl.wrapLogin}`}>
        <div className={cl.conteiner} id={cl.preview}>
          <ImageLoading
            src='/auth-hero.svg'
            alt='anidale'
          />
        </div>
        <FormSignup />
      </div>
    </Content>
  )
}
