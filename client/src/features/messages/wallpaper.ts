import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'

/**
 * Обои чата. Выбор общий для всех диалогов и хранится на устройстве (localStorage):
 * сервер про обои не знает. Своя картинка сжимается и лежит там же как data-URL.
 */

export type WallId = 'plain' | 'doodles' | 'sunset' | 'ocean' | 'mint' | 'graphite' | 'sand' | 'rose' | 'custom'

/** Готовые варианты по порядку в выборе. Цвета — в ui.module.css (.wall[data-wall=…]) для обеих тем. */
export const WALLPAPERS: { id: Exclude<WallId, 'custom'>; name: string }[] = [
  { id: 'plain', name: 'Обычный' },
  { id: 'doodles', name: 'Узор' },
  { id: 'sunset', name: 'Закат' },
  { id: 'ocean', name: 'Океан' },
  { id: 'mint', name: 'Мята' },
  { id: 'graphite', name: 'Графит' },
  { id: 'sand', name: 'Песок' },
  { id: 'rose', name: 'Роза' },
]

interface WallpaperStore {
  wall: WallId
  /** Своя картинка (data-URL JPEG) или пусто. */
  image: string
  setWall: (wall: WallId) => void
  setImage: (image: string) => void
}

/** localStorage, который не роняет приложение, если место кончилось или хранилище недоступно. */
const safeStorage = {
  getItem: (name: string) => {
    try {
      return localStorage.getItem(name)
    } catch {
      return null
    }
  },
  setItem: (name: string, value: string) => {
    try {
      localStorage.setItem(name, value)
    } catch {
      // Не поместилось: выбор живёт до перезагрузки страницы
    }
  },
  removeItem: (name: string) => {
    try {
      localStorage.removeItem(name)
    } catch {
      // ничего
    }
  },
}

export const useWallpaperStore = create(
  persist<WallpaperStore>(
    (set) => ({
      wall: 'plain',
      image: '',
      setWall: (wall) => set({ wall }),
      setImage: (image) => set({ image, wall: image ? 'custom' : 'plain' }),
    }),
    { name: 'chat_wallpaper', storage: createJSONStorage(() => safeStorage) },
  ),
)

/** Какие обои показывать: своя картинка выбрана, но пропала — обычный фон. */
export const effectiveWall = (wall: WallId, image: string): WallId => (wall === 'custom' && !image ? 'plain' : wall)

/** Наибольшая сторона своей картинки после сжатия: хватает на экран компьютера и не переполняет localStorage. */
const MAX_SIDE = 1600
/** Предел data-URL: localStorage обычно 5 МБ на сайт, остальное нужно другим данным. */
const MAX_DATA_URL = 1_500_000

/** Сжимает выбранную картинку в JPEG для хранения на устройстве. */
export const compressWallpaper = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    if (!file.type.startsWith('image/')) {
      reject(new Error('Выберите картинку'))
      return
    }
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      URL.revokeObjectURL(url)
      const scale = Math.min(1, MAX_SIDE / Math.max(img.naturalWidth, img.naturalHeight))
      const canvas = document.createElement('canvas')
      canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
      canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        reject(new Error('Не удалось обработать картинку'))
        return
      }
      ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
      // Сначала хорошее качество; не влезает — сильнее сжимаем
      for (const quality of [0.82, 0.7, 0.55, 0.4]) {
        const data = canvas.toDataURL('image/jpeg', quality)
        if (data.length <= MAX_DATA_URL) {
          resolve(data)
          return
        }
      }
      reject(new Error('Картинка слишком большая'))
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('Не удалось открыть картинку'))
    }
    img.src = url
  })
