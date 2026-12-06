import { useEffect } from 'react'
import { Link } from 'react-router-dom'

import { LEGAL, SOCIAL } from '@/shared/config/legal'

import cl from './ui.module.css'

const FEATURES: { title: string; text: string; link: string }[] = [
  {
    title: 'Аниме',
    text: 'Каталог с поиском и фильтрами, расписание новых серий, просмотр онлайн и ваш список: смотрю, буду смотреть, просмотрено.',
    link: '/anime',
  },
  {
    title: 'Лента',
    text: 'Записи, арты, AMV, опросы и обсуждения. Подписывайтесь на друзей и сообщества, отмечайте понравившееся, сохраняйте в закладки.',
    link: '/feed',
  },
  {
    title: 'Сообщества',
    text: 'Группы по любимым тайтлам, жанрам и студиям — открытые и закрытые, со своей лентой и участниками.',
    link: '/communities',
  },
  {
    title: 'Общение',
    text: 'Друзья, личные сообщения, истории и комментарии — всё, что нужно, чтобы найти тех, кто смотрит то же, что и вы.',
    link: '/feed',
  },
  {
    title: 'Статьи',
    text: 'Обзоры, разборы и подборки от пользователей: пишите свои и читайте чужие.',
    link: '/feed',
  },
  {
    title: 'Музыка',
    text: 'Опенинги, эндинги и саундтреки: собирайте плейлист и слушайте прямо на сайте.',
    link: '/music',
  },
]

/** Страница «О сайте»: что такое AniDale, что здесь можно делать и как связаться. */
export const About = () => {
  useEffect(() => {
    const previous = document.title
    document.title = 'О сайте — AniDale'
    return () => {
      document.title = previous
    }
  }, [])

  const contacts = [
    LEGAL.contactEmail && { label: 'Почта', href: `mailto:${LEGAL.contactEmail}`, text: LEGAL.contactEmail },
    SOCIAL.vk && { label: 'ВКонтакте', href: SOCIAL.vk, text: SOCIAL.vk.replace(/^https?:\/\//, '') },
    SOCIAL.telegram && { label: 'Telegram', href: SOCIAL.telegram, text: SOCIAL.telegram.replace(/^https?:\/\//, '') },
  ].filter(Boolean) as { label: string; href: string; text: string }[]

  return (
    <article className={cl.page}>
      <h1>О сайте</h1>
      <p className={cl.lead}>
        AniDale — социальная сеть для тех, кто любит аниме. Здесь можно найти, что посмотреть, следить за выходом новых
        серий, вести свой список просмотренного и общаться с людьми с похожими вкусами.
      </p>

      <div className={cl.grid}>
        {FEATURES.map((item) => (
          <Link key={item.title} to={item.link} className={cl.card}>
            <h2>{item.title}</h2>
            <p>{item.text}</p>
          </Link>
        ))}
      </div>

      <h2>Бесплатно и без лишнего</h2>
      <p>
        Пользоваться сайтом можно бесплатно. Мы не продаём данные пользователей, не используем рекламные и аналитические
        cookie, а пароли храним только в виде хеша. Подробнее — в{' '}
        <Link to='/privacy'>политике обработки персональных данных</Link>.
      </p>

      <h2>Правила общения</h2>
      <p>
        Уважайте собеседников, не публикуйте чужие личные данные, спам и запрещённые материалы. Спойлеры лучше
        предупреждать. Того, кто мешает, можно добавить в чёрный список в настройках.
      </p>

      <h2>Связаться с нами</h2>
      {contacts.length > 0 ? (
        <ul className={cl.contacts}>
          {contacts.map((c) => (
            <li key={c.label}>
              {c.label}:{' '}
              <a href={c.href} target={c.href.startsWith('mailto:') ? undefined : '_blank'} rel='noopener noreferrer'>
                {c.text}
              </a>
            </li>
          ))}
        </ul>
      ) : (
        <p>Вопросы, предложения и сообщения об ошибках — в личные сообщения администрации сайта.</p>
      )}
    </article>
  )
}
