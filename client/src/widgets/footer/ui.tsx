import { Link } from 'react-router-dom'

import { SOCIAL } from '@/shared/config/legal'

import cl from './ui.module.css'

const LINKS = [
  { to: '/about', text: 'О сайте' },
  { to: '/anime/catalog', text: 'Каталог аниме' },
  { to: '/communities', text: 'Сообщества' },
  { to: '/privacy', text: 'Конфиденциальность' },
]

/** Подвал на всех страницах: разделы, документы и соцсети сайта. */
export const Footer = () => {
  const social = [
    SOCIAL.vk && { href: SOCIAL.vk, text: 'ВКонтакте' },
    SOCIAL.telegram && { href: SOCIAL.telegram, text: 'Telegram' },
  ].filter(Boolean) as { href: string; text: string }[]

  return (
    <footer className={cl.footer}>
      <nav className={cl.links} aria-label='О сайте'>
        {LINKS.map((link) => (
          <Link key={link.to} to={link.to}>
            {link.text}
          </Link>
        ))}
        {social.map((link) => (
          <a key={link.href} href={link.href} target='_blank' rel='noopener noreferrer'>
            {link.text}
          </a>
        ))}
      </nav>
      <p className={cl.copy}>© {new Date().getFullYear()} AniDale</p>
    </footer>
  )
}
