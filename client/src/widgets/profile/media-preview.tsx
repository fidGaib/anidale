import { useQuery } from '@apollo/client'
import { useState } from 'react'

import { toTrack, useMusicStore } from '@/features/music/module'
import { storageUrl } from '@/shared/config'
import { MUSIC_BY_USER } from '@/shared/graphql/documents/music'
import { GET_PHOTOS } from '@/shared/graphql/documents/photos'
import { GET_VIDEOS } from '@/shared/graphql/documents/videos'
import { imageUrl, thumbUrl } from '@/shared/lib/image-source'
import { openPhotos } from '@/shared/lib/photo-viewer'
import { formatFileSize } from '@/shared/lib/time'
import { pickVideoFile } from '@/shared/lib/video-source'
import { Tabs } from '@/shared/ui/tabs'

import cl from './media-preview.module.css'
import { PreviewTab, pickPreviewTab } from './preview-tabs'

const TITLES: Record<PreviewTab, string> = { music: 'Музыка', photos: 'Фото', videos: 'Видео' }
/** Какой раздел профиля открывает вкладка (номер layout в ArtWork). */
const LAYOUT = { music: 2, videos: 3, photos: 4, anime: 5 } as const
type TabId = keyof typeof LAYOUT
const MUSIC_SHOWN = 4
const PHOTOS_SHOWN = 6
const VIDEOS_SHOWN = 4

interface Props {
  /** Чей профиль открыт. */
  id: number
  /** Сколько всего фото, видео и аниме в списках: числа во вкладках. */
  counts: { photos: number; videos: number; anime: number }
  /** Открыть полную вкладку профиля (2 — музыка, 3 — видео, 4 — фото, 5 — аниме). */
  onShowAll: (layout: number) => void
}

/**
 * Блок над стеной, как в ВК: вкладки «Музыка», «Фото N», «Видео N», «Аниме N».
 * В непустой вкладке — несколько последних элементов; пустая вкладка и «Аниме» сразу открывают полный раздел.
 */
export const MediaPreview = ({ id, counts, onShowAll }: Props) => {
  const [chosen, setChosen] = useState<PreviewTab | null>(null)
  const currentId = useMusicStore((s) => s.currentId)
  const isPlaying = useMusicStore((s) => s.isPlaying)
  const playOne = useMusicStore((s) => s.playOne)

  const music = useQuery(MUSIC_BY_USER, { variables: { id, limit: MUSIC_SHOWN, page: 0 }, skip: !id })
  const photos = useQuery(GET_PHOTOS, { variables: { id, limit: PHOTOS_SHOWN, offset: 0 }, skip: !id })
  const videos = useQuery(GET_VIDEOS, { variables: { id, limit: VIDEOS_SHOWN, offset: 0 }, skip: !id })

  const tracks = (music.data?.getMusic ?? []).map(toTrack)
  const photoList = photos.data?.getPhotos ?? []
  const videoList = videos.data?.getVideos ?? []

  const tab = pickPreviewTab({ music: tracks.length, photos: photoList.length, videos: videoList.length }, chosen)
  const previewed = (t: TabId) =>
    t === 'music' ? tracks.length > 0 : t === 'photos' ? photoList.length > 0 : t === 'videos' ? videoList.length > 0 : false
  const items: { id: TabId; title: string; count?: number; show?: boolean }[] = [
    { id: 'music', title: TITLES.music, show: tracks.length > 0 },
    { id: 'photos', title: TITLES.photos, count: counts.photos },
    { id: 'videos', title: TITLES.videos, count: counts.videos },
    { id: 'anime', title: 'Аниме', count: counts.anime },
  ]
  const pick = (t: TabId) => (t !== 'anime' && previewed(t) ? setChosen(t) : onShowAll(LAYOUT[t]))

  const openPhoto = (index: number) =>
    openPhotos(
      photoList.map((photo) => ({ src: imageUrl(photo.medium || photo.small || photo.high) })),
      index,
    )

  return (
    <section className={`playground ${cl.card}`}>
      <Tabs
        className={`${cl.tabs} ${tab ? '' : cl.tabsOnly}`}
        items={items}
        value={(tab ?? '') as TabId}
        onChange={pick}
      />

      {tab === 'music' && (
        <div className={cl.tracks}>
          {tracks.map((track) => {
            const active = currentId === track.id
            return (
              <button key={track.id} type='button' className={cl.track} onClick={() => playOne(track, tracks)}>
                <span className={`${cl.play} ${active ? cl.playActive : ''}`}>{active && isPlaying ? '❚❚' : '▶'}</span>
                <span className={cl.trackText}>
                  <span className={cl.trackTitle}>{track.title}</span>
                  <span className={cl.trackArtist}>{track.artist}</span>
                </span>
                <span className={cl.trackSize}>{formatFileSize(track.size)}</span>
              </button>
            )
          })}
        </div>
      )}

      {tab === 'photos' && (
        <div className={cl.photos}>
          {photoList.map((photo, index) => (
            <button
              key={`${photo.source}-${photo.id}`}
              type='button'
              className={cl.photo}
              onClick={() => openPhoto(index)}
            >
              <img src={thumbUrl(photo.small, photo.medium)} alt='' loading='lazy' />
            </button>
          ))}
        </div>
      )}

      {tab === 'videos' && (
        <div className={cl.videos}>
          {videoList.map((video) => (
            <button key={video.id} type='button' className={cl.video} onClick={() => onShowAll(3)} title={video.title}>
              <video src={storageUrl(pickVideoFile(video))} preload='metadata' muted playsInline />
              <span className={cl.videoPlay}>▶</span>
              <span className={cl.videoTitle}>{video.title}</span>
            </button>
          ))}
        </div>
      )}

      {tab && (
        <button type='button' className={cl.showAll} onClick={() => onShowAll(LAYOUT[tab])}>
          Показать всё
        </button>
      )}
    </section>
  )
}
