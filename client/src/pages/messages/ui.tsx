import { useParams } from 'react-router-dom'

import { Chat, ConversationList } from '@/features/messages'

import cl from './ui.module.css'

export const Messages = () => {
  document.title = 'AniDale - Сообщения'
  const { userId } = useParams()
  const parsed = userId ? parseInt(userId) : NaN
  const activeId = Number.isFinite(parsed) ? parsed : null

  return (
    // Одна карточка: слева диалоги, справа открытый чат. На узких экранах — что-то одно
    <div className={`playground ${cl.page} ${activeId !== null ? cl.chatOpen : ''}`}>
      <aside className={cl.list}>
        <ConversationList activeId={activeId} />
      </aside>
      <section className={cl.chat}>
        {activeId !== null ? (
          <Chat userId={activeId} />
        ) : (
          <div className={cl.empty}>
            <img className={cl.emptyIcon} src='/icons/chat.svg' alt='' />
            <p className={cl.emptyTitle}>Выберите диалог</p>
            <p className={cl.emptyText}>или откройте профиль человека и нажмите «Написать»</p>
          </div>
        )}
      </section>
    </div>
  )
}
