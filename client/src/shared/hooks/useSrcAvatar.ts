import { type ImageWidth, imageUrl } from '@/shared/lib/image-source'

/**
 * Адрес аватара или обложки. Путь из хранилища ("avatars/ab/abcd") превращается в ссылку на вариант
 * нужной ширины (аватару хватает 480 px), остальное (иконки по умолчанию) возвращается как есть.
 * width = null — полный размер, для обложки во всю ширину.
 */
export const useSrcAvatar = (avatar: string, width: ImageWidth | null = 480) => {
  if (!avatar) return avatar
  // Свои картинки клиента (/avatars/default-1.svg) и полные ссылки — как есть
  if (avatar.startsWith('/') || avatar.includes('://')) return avatar
  if (avatar.split('/').length === 3) return imageUrl(avatar, width ?? undefined)
  else return avatar
}
