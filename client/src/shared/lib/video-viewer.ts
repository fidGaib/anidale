import { create } from 'zustand'

/** Видео для полноэкранного просмотра. */
export interface ViewerVideo {
  id: number
  title: string
  file: string
  fileAv1?: string | null
  hls?: string | null
  /** Автор: свои видео сохранить нельзя. */
  ownerId?: number | null
  ownerLogin?: string | null
  ownerAvatar?: string | null
  saved?: boolean | null
}

interface VideoViewerStore {
  video: ViewerVideo | null
  /** Пост с этим видео: справа покажутся автор, описание, лайки, просмотры и комментарии. */
  postId: number | null
  show: (video: ViewerVideo, postId?: number | null) => void
  close: () => void
}

export const useVideoViewer = create<VideoViewerStore>()((set) => ({
  video: null,
  postId: null,
  show: (video, postId = null) => set({ video, postId }),
  close: () => set({ video: null, postId: null }),
}))

/** Открывает просмотр видео из любого места приложения; окно рисует VideoViewerHost. */
export const openVideo = (video: ViewerVideo, postId: number | null = null) =>
  useVideoViewer.getState().show(video, postId)
