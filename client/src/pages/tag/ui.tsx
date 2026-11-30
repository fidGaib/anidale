import { useEffect } from 'react'
import { useParams } from 'react-router-dom'

import { normalizeTag } from '@/shared/ui/rich-text'
import Posts from '@/widgets/post'

import cl from './ui.module.css'

/** Записи с хэштегом: /tag/аниме. Права и порядок — на сервере (как в общей ленте). */
export const TagFeed = () => {
  const raw = useParams().tag ?? ''
  const tag = normalizeTag(raw)
  useEffect(() => {
    document.title = `AniDale - #${tag ?? raw}`
  }, [tag, raw])

  return (
    <div className={cl.layout}>
      <div className={`playground ${cl.head}`}>
        <h1 className={cl.title}>#{tag ?? raw}</h1>
        <p className={cl.hint}>Записи с этим хэштегом, новые сверху</p>
      </div>
      {tag ? <Posts key={tag} tag={tag} /> : <p className={`playground ${cl.head}`}>Это не хэштег</p>}
    </div>
  )
}
