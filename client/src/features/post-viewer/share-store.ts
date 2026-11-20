import { create } from 'zustand'

import { postLink } from './post-link'

export interface ShareTarget {
  /** Заголовок окна. */
  title: string
  /** Ссылка, которую копируют и отправляют в сообщении. */
  link: string
  /** Пост можно репостнуть на свою страницу; у остального (например, истории) — только ссылка. */
  post?: { id: number; repostsCount: number }
}

interface ShareStore {
  target: ShareTarget | null
  open: (target: ShareTarget) => void
  close: () => void
}

export const useShareStore = create<ShareStore>()((set) => ({
  target: null,
  open: (target) => set({ target }),
  close: () => set({ target: null }),
}))

/** Открывает окно «Поделиться» для поста. */
export const openShare = (id: number, repostsCount = 0) =>
  useShareStore.getState().open({ title: 'Поделиться постом', link: postLink(id), post: { id, repostsCount } })

/** Открывает окно «Поделиться» для произвольной ссылки: скопировать или отправить сообщением. */
export const openShareLink = (title: string, link: string) => useShareStore.getState().open({ title, link })
