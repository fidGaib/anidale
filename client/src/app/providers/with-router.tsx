import { ApolloProvider } from '@apollo/client'
import React, { Suspense, lazy } from 'react'
import { BrowserRouter } from 'react-router-dom'
import { ThemeProvider } from 'styled-components'

import { BottomNav } from '@/features/header/bottom-nav'
import { ScrollTopButton } from '@/features/header/scroll-top-button'
import { CreateSheet } from '@/features/header/create-sheet'
import { MessagesBridge } from '@/features/messages/bridge'
import { useMusicStore } from '@/features/music/module'
import { NotificationsBridge } from '@/features/notifications/bridge'
import { useOpenedPostId } from '@/features/post-viewer/post-link'
import { useShareStore } from '@/features/post-viewer/share-store'
import { useStoriesStore } from '@/features/stories/module'
import Loader from '@/shared/loader'
import { usePhotoViewer } from '@/shared/lib/photo-viewer'
import { useVideoViewer } from '@/shared/lib/video-viewer'
import { EmailConfirmationBanner } from '@/widgets/email-confirmation'
import { Footer } from '@/widgets/footer'
import Header from '@/widgets/header'

/**
 * Тяжёлые окна поверх страниц грузим только когда их открыли: их код и стили
 * не участвуют в первой загрузке. Условие монтирования — состояние хранилища,
 * поэтому без открытия окна чанк вообще не запрашивается.
 */
const PostModalHost = lazy(() =>
  import('@/features/post-viewer/ui').then((module) => ({ default: module.PostModalHost })),
)
const ShareDialogHost = lazy(() =>
  import('@/features/post-viewer/share-dialog').then((module) => ({ default: module.ShareDialogHost })),
)
const PhotoViewerHost = lazy(() =>
  import('@/features/photo-viewer/ui').then((module) => ({ default: module.PhotoViewerHost })),
)
const VideoViewerHost = lazy(() =>
  import('@/features/video-viewer/ui').then((module) => ({ default: module.VideoViewerHost })),
)
const GlobalPlayer = lazy(() =>
  import('@/features/music/ui').then((module) => ({ default: module.GlobalPlayer })),
)
const StoryViewerHost = lazy(() =>
  import('@/features/stories/ui').then((module) => ({ default: module.StoryViewerHost })),
)

/** Окна, которым нужен только их собственный чанк: появляются по действию пользователя. */
const DeferredHosts = () => {
  const postId = useOpenedPostId()
  const shareTarget = useShareStore((store) => store.target)
  const photoOpen = usePhotoViewer((store) => store.open)
  const video = useVideoViewer((store) => store.video)
  const storyViewer = useStoriesStore((store) => store.viewer)
  return (
    <Suspense fallback={null}>
      {postId != null && <PostModalHost />}
      {shareTarget != null && <ShareDialogHost />}
      {photoOpen && <PhotoViewerHost />}
      {video != null && <VideoViewerHost />}
      {storyViewer != null && <StoryViewerHost />}
    </Suspense>
  )
}

import GlobalStyles from '../globalStyles'
import { useDarkModeStore } from '@/shared/lib/theme'
import { darkTheme, lightTheme } from '../themes'
import { client } from '@/shared/api/apollo-client'
import { ErrorBoundary } from './error-boundary'
import { ScrollToTop } from './scroll-to-top'
import { SocketProvider } from './socket-context'

export const withRouter = (Component: () => React.ReactElement) =>
  function WithRouter() {
    const theme = useDarkModeStore((store) => store.theme)
    const playingTrack = useMusicStore((store) => store.currentId)
    return (
      <ApolloProvider client={client}>
        <ErrorBoundary>
          <SocketProvider>
            <BrowserRouter>
              <ScrollToTop />
              <ThemeProvider theme={theme === 'light' ? lightTheme : darkTheme}>
                <GlobalStyles />
                <Header />
                <EmailConfirmationBanner />
                <Suspense fallback={<Loader />}>
                  <Component />
                </Suspense>
                <Footer />
                {playingTrack != null && (
                  <Suspense fallback={null}>
                    <GlobalPlayer />
                  </Suspense>
                )}
                <BottomNav />
                <ScrollTopButton />
                <CreateSheet />
                <MessagesBridge />
                <NotificationsBridge />
                <DeferredHosts />
              </ThemeProvider>
            </BrowserRouter>
          </SocketProvider>
        </ErrorBoundary>
      </ApolloProvider>
    )
  }
