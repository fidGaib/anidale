import { ReactNode } from 'react'

import Content from '@/shared/content'

import cl from './layout.module.css'

const FEATURES = [
  'Каталог, расписание серий и свои списки',
  'Рецензии, оценки и обсуждения серий',
  'Лента, сообщества, арты и AMV',
]

/** Макет входа и регистрации: фирменная панель слева, форма справа; на телефоне панель сжимается в шапку. */
export const AuthLayout = ({ children }: { children: ReactNode }) => (
  <Content className={cl.page}>
    <div className={`playground ${cl.card}`}>
      <aside className={cl.brand}>
        <div className={cl.brandTop}>
          <img className={cl.logo} src='/icon-192.png' alt='' width={56} height={56} />
          <span className={cl.name}>AniDale</span>
        </div>
        <p className={cl.tagline}>Сообщество для тех, кто смотрит аниме</p>
        <ul className={cl.features}>
          {FEATURES.map((f) => (
            <li key={f}>{f}</li>
          ))}
        </ul>
      </aside>
      <div className={cl.main}>{children}</div>
    </div>
  </Content>
)
