import Content from '@/shared/content'
import { SettingsLayout } from '@/widgets/settings'

import cl from './ui.module.css'

export const Settings = () => {
  document.title = `AniDale - Настройки`
  return (
    <Content className={cl.page}>
      <SettingsLayout />
    </Content>
  )
}
