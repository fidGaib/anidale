import { Suspense, lazy, useState } from 'react'

import { CreateButton } from '@/features/header'
import { StoriesRow } from '@/features/stories'
import { assetUrl } from '@/shared/config'
import Posts from '@/widgets/post'

import { FeedAnimeSide, FeedAnimeStrip } from './anime-side'
import cl from './ui.module.css'
import { FeedVideos } from './videos'

/** Музыкальная вкладка ленты грузится только при открытии: плеер и его стили не нужны на первом экране. */
const ProfileMusicList = lazy(() =>
  import('@/features/music').then((module) => ({ default: module.ProfileMusicList })),
)

const tabs = [
  { icon: 'note.svg', text: 'Посты', layout: 1 },
  { icon: 'music.svg', text: 'Музыка', layout: 3 },
  { icon: 'video.svg', text: 'Видео', layout: 4 },
]

/** Лента: истории, переключатель «посты / музыка / видео», справа — аниме (на узком экране — полоса постеров). */
export const MeshBlockFeed = () => {
  const [layout, setLayout] = useState(1)
  return (
    <div className={cl.layout}>
      <div className={cl.main}>
        <div className={`playground ${cl.stories}`}>
          <StoriesRow />
        </div>
        <div className={cl.stripOnly}>
          <FeedAnimeStrip />
        </div>
        <div className={`playground ${cl.tabs}`} role='tablist' aria-label='Что показывать'>
          {tabs.map((tab) => (
            <button
              key={tab.layout}
              type='button'
              role='tab'
              aria-selected={layout === tab.layout}
              className={`${cl.tab} ${layout === tab.layout ? cl.tabActive : ''}`}
              onClick={() => setLayout(tab.layout)}
            >
              <img src={assetUrl('icons/' + tab.icon)} alt='' />
              {tab.text}
            </button>
          ))}
        </div>
        {layout === 1 && <Posts />}
        {layout === 3 && (
          <Suspense fallback={null}>
            <ProfileMusicList scope='all' canAdd={false} />
          </Suspense>
        )}
        {layout === 4 && <FeedVideos />}
      </div>
      <div className={cl.sideOnly}>
        <FeedAnimeSide />
      </div>
      <CreateButton />
    </div>
  )
}
