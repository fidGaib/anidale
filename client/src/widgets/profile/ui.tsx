import { useMutation, useQuery } from '@apollo/client'
import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'

import { useRefreshStore } from '@/entities/session'
import { ProfileMusicList } from '@/features/music'
import { PostDialog } from '@/features/profile'
import type { WallKind } from '@/features/profile'
import { CreateButton } from '@/features/header'
import { usePollDraft } from '@/features/poll'
import { BanDialog, ReportDialog } from '@/features/report'
import { useStoriesStore } from '@/features/stories'
import { AddStory } from '@/features/stories/add-story'
import { VideoUploadDialog } from '@/features/video-upload'
import { assetUrl } from '@/shared/config'
import { ANIME_LIST } from '@/shared/graphql/documents/anime'
import { PROFILE, SUBSCRIBE, UNSUBSCRIBE } from '@/shared/graphql/documents/users'
import ImageLoading from '@/shared/hooks/onLoadImage/onLoadImage'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { openPhotos } from '@/shared/lib/photo-viewer'
import { formatLastSeen, toTimestamp } from '@/shared/lib/time'
import { useVideoUpload } from '@/shared/lib/video-upload'
import ButtonUI from '@/shared/ui/button'
import { ContextMenu, ContextMenuItem } from '@/shared/ui/context-menu'

import Posts from '../post'
import { ProfileAnime } from './anime'
import { ProfileDetails } from './details'
import { buildDetails } from './details-model'
import { AvatarMenu } from './avatar-menu'
import { MediaPreview } from './media-preview'
import { ProfilePhotos } from './photos'
import { ProfileSide } from './side'
import cl from './ui.module.css'
import { useProfileAccess } from './use-access'
import { useOnline } from './use-online'
import { ProfileVideos } from './videos'
import { WallTabs } from './wall-tabs'

type RelationStatus = 'NONE' | 'FRIEND' | 'SUBSCRIBED' | 'SUBSCRIBER'

interface FriendStateData {
  status: string
  friendsCount: number
  subscribersCount: number
  subscriptionsCount: number
}

export const ArtWork = () => {
  const params = useParams()
  const id = parseInt(params.id || '')
  const navigate = useNavigate()
  const { data } = useQuery(PROFILE, { variables: { id }, fetchPolicy: 'network-only' })
  const videoUpload = useVideoUpload()
  const user = {
    login: data?.getUser?.login,
    avatar: data?.getUser?.avatar,
    status: data?.getUser?.status,
    city: data?.getUser?.city,
    work: data?.getUser?.work,
    education: data?.getUser?.education,
    about: data?.getUser?.about,
    website: data?.getUser?.website,
    birthDate: data?.getUser?.birthDate,
    backgroundImage: data?.getUser?.backgroundImage,
  }
  if (user.login) document.title = `${user.login} - Профиль`

  const [refreshData] = useRefreshStore((state) => [state.refreshData])
  const isOwn = refreshData.id === id
  const presence = useOnline(id, isOwn)
  // Чёрный список и приватность: что можно на этой странице (проверяет сервер, здесь — только вид)
  const access = useProfileAccess(id, isOwn)
  const restricted = !isOwn && (access.blocked || !access.canView)

  // Отношения с профилем: локальное состояние поверх ответа getFriendState,
  // чтобы кнопка и счётчики обновлялись сразу после подписки/отписки.
  const [relation, setRelation] = useState<FriendStateData | null>(null)
  const [subscribe, subscribeResult] = useMutation(SUBSCRIBE)
  const [unsubscribe, unsubscribeResult] = useMutation(UNSUBSCRIBE)
  useEffect(() => {
    setRelation(null)
  }, [id])

  const friendState = relation ?? data?.getFriendState ?? null
  const relationStatus = (friendState?.status ?? 'NONE') as RelationStatus
  const isFriend = relationStatus === 'FRIEND'
  const isFollowing = relationStatus === 'SUBSCRIBED' || isFriend

  // Счётчик фото меняется сразу после загрузки/удаления, не дожидаясь повторного запроса профиля
  const [photosDelta, setPhotosDelta] = useState(0)
  useEffect(() => {
    setPhotosDelta(0)
  }, [id])
  // Так же поступает счётчик видео
  const [videosDelta, setVideosDelta] = useState(0)
  useEffect(() => {
    setVideosDelta(0)
  }, [id])
  // Сколько аниме в списках: для счётчика «аниме»
  const { data: animeData } = useQuery(ANIME_LIST, { variables: { userId: id, limit: 1 }, skip: !id })
  const animeCounts = animeData?.animeListCounts
  const animeTotal = animeCounts
    ? animeCounts.watching + animeCounts.planned + animeCounts.completed + animeCounts.dropped
    : 0
  // Счётчики фото, видео и аниме показываются во вкладках блока над стеной
  const mediaCounts = {
    photos: Math.max(0, (data?.photosCount ?? 0) + photosDelta),
    videos: Math.max(0, (data?.videosCount ?? 0) + videosDelta),
    anime: animeTotal,
  }

  const toggleSubscription = async () => {
    try {
      if (isFollowing) {
        const res = await unsubscribe({ variables: { userId: id } })
        if (res.data?.unsubscribe) setRelation(res.data.unsubscribe)
      } else {
        const res = await subscribe({ variables: { userId: id } })
        if (res.data?.subscribe) setRelation(res.data.subscribe)
      }
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  const actionError = subscribeResult.error || unsubscribeResult.error
  const actionLoading = subscribeResult.loading || unsubscribeResult.loading

  // Меню «⋯»: те же действия, что и кнопками, плюс копирование ссылки на профиль
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const [dialog, setDialog] = useState<'report' | 'ban' | null>(null)
  const copyProfileLink = () => {
    void navigator.clipboard?.writeText(window.location.href).catch(() => undefined)
  }
  const menuItems: ContextMenuItem[] = [
    ...(isOwn
      ? [
          { label: 'Редактировать профиль', onClick: () => navigate('/settings'), svg: '/icons/edit.svg' },
          { label: 'Изменить обложку', onClick: () => navigate('/settings'), svg: '/icons/add_photo.svg' },
        ]
      : [
          {
            label: 'Написать сообщение',
            onClick: () => navigate(`/messages/${id}`),
            svg: '/icons/chat.svg',
            hidden: !access.canMessage,
          },
          {
            label: isFriend ? 'Удалить из друзей' : isFollowing ? 'Отписаться' : 'Подписаться',
            onClick: () => void toggleSubscription(),
            svg: isFollowing ? '/icons/unsubscribe_use.svg' : '/icons/friends.svg',
            hidden: !access.canBefriend && !isFollowing,
          },
        ]),
    { label: 'Скопировать ссылку', onClick: copyProfileLink, svg: '/icons/copy.svg' },
    ...(isOwn
      ? []
      : [
          access.blockedByMe
            ? { label: 'Разблокировать', onClick: () => void access.unblock(), svg: '/icons/friends.svg' }
            : {
                label: 'Заблокировать',
                onClick: () => {
                  void access.block().then((ok) => ok && setRelation(null))
                },
                svg: '/icons/unsubscribe_use.svg',
                danger: true,
              },
          { label: 'Пожаловаться', onClick: () => setDialog('report'), svg: '/icons/report.svg', hidden: !refreshData.id },
          {
            label: 'Заблокировать на сайте',
            onClick: () => setDialog('ban'),
            svg: '/icons/report.svg',
            danger: true,
            hidden: !refreshData.isAdmin,
          },
        ]),
  ]

  // Свой аватар берём из сессии: после смены или удаления он обновляется сразу, без перезагрузки профиля
  const avatarPath = (isOwn ? refreshData.avatar : '') || user.avatar || ''
  const avatar = useSrcAvatar(avatarPath)
  const [avatarMenu, setAvatarMenu] = useState(false)
  const newStoryRef = useRef<(() => void) | null>(null)
  const avatarRef = useRef<HTMLDivElement>(null)
  const cover = useSrcAvatar(user.backgroundImage || '', null)
  const birthTimestamp = toTimestamp(user.birthDate)
  const birthLabel = birthTimestamp
    ? new Date(birthTimestamp).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })
    : ''

  // Есть ли у человека активная история: тогда клик по аватару открывает её, а вокруг аватара цветная обводка
  const storyGroup = useStoriesStore((state) => state.groups.find((g) => g.user.id === id))
  const loadStories = useStoriesStore((state) => state.load)
  const openStory = useStoriesStore((state) => state.open)
  useEffect(() => {
    void loadStories()
  }, [loadStories, id])

  const [layout, isLayout] = useState(1)
  // Вкладка стены и поиск по постам: при смене профиля начинаем с «Главной»
  const [wallKind, setWallKind] = useState<WallKind>('all')
  const [wallSearch, setWallSearch] = useState('')
  // Окно нового поста открывается из меню «Создать»
  const [composerOpen, setComposerOpen] = useState(false)
  // Окно загрузки видео; videosKey обновляет вкладку «Видео» после загрузки
  const [videoDialog, setVideoDialog] = useState(false)
  const [videosKey, setVideosKey] = useState(0)
  useEffect(() => {
    setWallKind('all')
    setWallSearch('')
    setComposerOpen(false)
    setVideoDialog(false)
  }, [id])

  // Пункт меню «Создать» (шапка, плавающая кнопка) приходит сюда как ?create=post|poll|photo|video
  const [searchParams, setSearchParams] = useSearchParams()
  const createAction = searchParams.get('create')
  useEffect(() => {
    if (!createAction || !isOwn) return
    if (createAction === 'post' || createAction === 'poll') {
      if (createAction === 'poll') usePollDraft.setState({ open: true })
      isLayout(1)
      setComposerOpen(true)
    } else if (createAction === 'photo') {
      isLayout(4)
    } else if (createAction === 'video') {
      if (videoUpload) setVideoDialog(true)
      else isLayout(3)
    }
    setSearchParams({}, { replace: true })
  }, [createAction, isOwn, videoUpload, setSearchParams])

  return (
    <>
      <div className={`playground ${cl.card}`}>
        <div className={cl.cover}>
          <div className={cl.coverGradient} />
          {cover && <ImageLoading className={cl.coverImage} src={cover} />}
          <div className={cl.coverActions}>
            {isOwn && (
              <Link to='/settings' className={cl.iconButton} title='Редактировать профиль' aria-label='Редактировать профиль'>
                <img src={assetUrl('icons/edit.svg')} alt='' />
              </Link>
            )}
          <button
            className={cl.iconButton}
            title='Действия'
            aria-haspopup='menu'
            onClick={(e) => {
              if (menu) {
                setMenu(null)
                return
              }
              const rect = e.currentTarget.getBoundingClientRect()
              setMenu({ x: rect.left, y: rect.bottom + 4 })
            }}
          >
            <img src={assetUrl('icons/menu_post.svg')} alt='' />
          </button>
          </div>
        </div>

        <div className={cl.head}>
          <div className={cl.avatarWrap} ref={avatarRef}>
            <ImageLoading
              onClick={() => {
                if (isOwn) setAvatarMenu((open) => !open)
                else if (storyGroup) openStory(id)
                else if (avatar) openPhotos([{ src: avatar, name: user.login || 'avatar' }])
              }}
              title={isOwn ? 'Фотография профиля' : storyGroup ? 'Смотреть историю' : undefined}
              className={`${cl.avatar} ${storyGroup ? (storyGroup.allSeen ? cl.storySeen : cl.storyNew) : ''}`}
              src={avatar}
            />
            {presence.online && !restricted && <span className={cl.onlineDot} title='В сети' />}
            {isOwn && avatarMenu && (
              <AvatarMenu
                avatarSrc={avatar}
                avatarPath={avatarPath}
                hasStory={!!storyGroup}
                onOpenStory={() => openStory(id)}
                onNewStory={() => newStoryRef.current?.()}
                onOpenPhoto={() => openPhotos([{ src: avatar, name: user.login || 'avatar' }])}
                onClose={() => setAvatarMenu(false)}
                anchor={avatarRef.current}
              />
            )}
          </div>

          <div className={cl.identity}>
            <h1 className={cl.name}>
              {user.login || 'not found :('}
            </h1>
            {!access.blocked && (
              <span className={`${cl.presence} ${presence.online ? cl.presenceOnline : ''}`}>
                {formatLastSeen(presence.online, presence.lastSeenAt, presence.hidden)}
              </span>
            )}
            {restricted ? null : user.status ? (
              <p className={cl.status}>{user.status}</p>
            ) : isOwn ? (
              <Link to='/settings' className={cl.status}>
                Добавить статус
              </Link>
            ) : (
              <span className={cl.statusMuted}>Без статуса</span>
            )}
          </div>

          <div className={cl.actions}>
            {isOwn ? null : access.blockedByMe ? (
              <ButtonUI onClick={() => void access.unblock()} disabled={access.loading}>
                Разблокировать
              </ButtonUI>
            ) : (
              <>
                {access.canMessage && (
                  <Link to={`/messages/${id}`}>
                    <ButtonUI>Написать сообщение</ButtonUI>
                  </Link>
                )}
                {(access.canBefriend || isFollowing) && (
                  <ButtonUI onClick={toggleSubscription} disabled={actionLoading}>
                    {isFriend ? 'Удалить из друзей' : isFollowing ? 'Отписаться' : 'Подписаться'}
                  </ButtonUI>
                )}
              </>
            )}
            {(actionError || access.error) && (
              <p className={cl.actionError}>{(actionError || access.error)?.message}</p>
            )}
          </div>
        </div>

        {restricted ? (
          <div className={cl.restricted} data-testid='profile-restricted'>
            <b>{access.blocked ? 'Пользователь ограничил доступ к своей странице' : 'Это закрытый профиль'}</b>
            <span>
              {access.blocked
                ? 'Вы не можете смотреть страницу, писать сообщения и комментировать записи.'
                : 'Записи, друзей и фото видят только друзья. Подпишитесь, чтобы стать другом.'}
            </span>
          </div>
        ) : (
          <>
            <ProfileDetails rows={buildDetails({ ...user, birth: birthLabel })} isOwn={isOwn} />
          </>
        )}
      </div>

      {!restricted && (
        <div className={cl.layout}>
          <div className={cl.main}>
            {layout !== 1 && (
              <button type='button' className={cl.backToWall} onClick={() => isLayout(1)}>
                ← К стене
              </button>
            )}
            {layout === 1 && (
              <>
                <MediaPreview id={id} counts={mediaCounts} onShowAll={isLayout} />
                <WallTabs
                  isOwn={isOwn}
                  kind={wallKind}
                  onKind={setWallKind}
                  search={wallSearch}
                  onSearch={setWallSearch}
                />
                <Posts kind={wallKind} search={wallSearch} fill />
              </>
            )}
            {layout === 2 && <ProfileMusicList scope={id} canAdd={isOwn} />}
            {layout === 5 && <ProfileAnime userId={id} isOwn={isOwn} />}
            {layout === 4 && (
              <ProfilePhotos
                id={id}
                isOwn={isOwn}
                onCountChange={(delta) => setPhotosDelta((value) => value + delta)}
              />
            )}
            {layout === 3 && (
              <ProfileVideos
                key={videosKey}
                id={id}
                isOwn={isOwn}
                onAdd={videoUpload ? () => setVideoDialog(true) : undefined}
                onCountChange={(delta) => setVideosDelta((value) => value + delta)}
              />
            )}
          </div>
          <aside className={cl.aside}>
            <ProfileSide
              id={id}
              isOwn={isOwn}
              friendsCount={friendState?.friendsCount ?? 0}
              subscribersCount={friendState?.subscribersCount ?? 0}
              subscriptionsCount={friendState?.subscriptionsCount ?? 0}
            />
          </aside>
        </div>
      )}
      {isOwn && videoUpload && videoDialog && (
        <VideoUploadDialog
          onClose={() => setVideoDialog(false)}
          onUploaded={(count) => {
            setVideosDelta((value) => value + count)
            setVideosKey((key) => key + 1)
            isLayout(3)
          }}
        />
      )}
      {isOwn && !restricted && <CreateButton />}
      {isOwn && composerOpen && <PostDialog onClose={() => setComposerOpen(false)} />}
      {isOwn && <AddStory openRef={newStoryRef} />}
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => setMenu(null)} />}
      {dialog === 'report' && (
        <ReportDialog title='Пожаловаться на профиль' target={{ type: 'user', id }} onClose={() => setDialog(null)} />
      )}
      {dialog === 'ban' && <BanDialog user={{ id, login: user.login ?? '' }} onClose={() => setDialog(null)} />}
    </>
  )
}
