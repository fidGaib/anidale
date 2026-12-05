import { useMutation } from '@apollo/client'
import { DragEvent, useEffect, useMemo, useRef, useState } from 'react'

import { useRefreshStore } from '@/entities/session'
import { MentionTextarea } from '@/features/mentions'
import { MusicPicker } from '@/features/music'
import { PollEditor, draftProblem, usePollDraft } from '@/features/poll'
import { VideoPicker } from '@/features/video-upload'
import { assetUrl } from '@/shared/config'
import { CREATE_POST } from '@/shared/graphql/documents/posts'
import { useVideoUpload } from '@/shared/lib/video-upload'
import { Btn } from '@/shared/ui/btn'
import { DeleteIcon } from '@/shared/ui/delete-icon'
import { Dialog } from '@/shared/ui/dialog'
import { EmojiPanel } from '@/shared/ui/emoji-panel'
import { FormError } from '@/shared/ui/notice'
import { CompressToggle } from '@/shared/ui/compress-toggle'
import { UploadProgress } from '@/shared/ui/progress'

import { MAX_POST_TRACKS, usePostStore } from './module'
import cl from './ui.module.css'

const MAX_LENGTH = 255

/** Превью выбранных файлов: адреса освобождаются, когда файлы убирают или окно закрывается. */
const usePreviews = (files: File[]) => {
  const urls = useMemo(() => files.map((file) => URL.createObjectURL(file)), [files])
  useEffect(() => () => urls.forEach((url) => URL.revokeObjectURL(url)), [urls])
  return urls
}

/**
 * Окно «Новый пост»: область для фото и видео (кнопка или перетаскивание), текст со смайликами и публикация.
 * Черновик (текст и файлы) хранится в сторе, поэтому окно можно закрыть и вернуться.
 */
export const PostDialog = ({
  onClose,
  communityId,
  onPublished,
}: {
  onClose: () => void
  communityId?: number
  /** Запись отправлена на сервер (в сообществе участника она уйдёт на проверку). */
  onPublished?: () => void
}) => {
  const [refreshData] = useRefreshStore((state) => [state.refreshData])
  const description = usePostStore((s) => s.description)
  const images = usePostStore((s) => s.images)
  const videos = usePostStore((s) => s.videos)
  const errorCreate = usePostStore((s) => s.error_create)
  const uploadProgress = usePostStore((s) => s.uploadProgress)
  const changeText = usePostStore((s) => s.changeText)
  const setFiles = usePostStore((s) => s.setFiles)
  const setVideoFiles = usePostStore((s) => s.setVideoFiles)
  const removeImage = usePostStore((s) => s.removeImage)
  const uncompressed = usePostStore((s) => s.uncompressed)
  const setUncompressed = usePostStore((s) => s.setUncompressed)
  const imageLayout = usePostStore((s) => s.imageLayout)
  const setImageLayout = usePostStore((s) => s.setImageLayout)
  const removeVideo = usePostStore((s) => s.removeVideo)
  const send = usePostStore((s) => s.send)
  const [createPost, { error, loading }] = useMutation(CREATE_POST)

  const imageUrls = usePreviews(images)
  const videoUrls = usePreviews(videos)
  const music = usePostStore((s) => s.music)
  const pickedMusic = usePostStore((s) => s.pickedMusic)
  const pickedVideos = usePostStore((s) => s.pickedVideos)
  const pickVideos = usePostStore((s) => s.pickVideos)
  const unpickVideo = usePostStore((s) => s.unpickVideo)
  const [pickingVideo, setPickingVideo] = useState(false)
  const setMusicFiles = usePostStore((s) => s.setMusicFiles)
  const removeMusic = usePostStore((s) => s.removeMusic)
  const pickMusic = usePostStore((s) => s.pickMusic)
  const unpickMusic = usePostStore((s) => s.unpickMusic)
  const audioInput = useRef<HTMLInputElement>(null)
  const [picking, setPicking] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const textarea = useRef<HTMLTextAreaElement>(null)
  const [dragging, setDragging] = useState(false)
  // Загрузка видео выключена на сервере (VIDEO_UPLOAD): к записи можно приложить только фото
  const videoUpload = useVideoUpload()
  const [videoRefused, setVideoRefused] = useState(false)
  const [emojiOpen, setEmojiOpen] = useState(false)

  const hasMedia = images.length + videos.length > 0
  const hasMusic = music.length + pickedMusic.length > 0
  const hasPicked = pickedVideos.length > 0
  const pollDraft = usePollDraft()
  const pollProblem = draftProblem(pollDraft)
  const canSend =
    (description.trim().length > 0 || hasMedia || hasMusic || hasPicked || pollDraft.open) &&
    !pollProblem &&
    !loading && uploadProgress === null

  const addFiles = (list: FileList | File[]) => {
    const files = Array.from(list)
    const photos = files.filter((f) => f.type.startsWith('image/'))
    const clips = files.filter((f) => f.type.startsWith('video/'))
    if (photos.length) void setFiles(photos)
    setVideoRefused(clips.length > 0 && !videoUpload)
    if (clips.length && videoUpload) setVideoFiles(clips)
  }

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    addFiles(e.dataTransfer.files)
  }

  const insertEmoji = (emoji: string) => {
    const el = textarea.current
    const start = el?.selectionStart ?? description.length
    const end = el?.selectionEnd ?? description.length
    changeText(description.slice(0, start) + emoji + description.slice(end))
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(start + emoji.length, start + emoji.length)
    })
  }

  const publish = async () => {
    if (!canSend) return
    await send(createPost, refreshData.id ?? 0, communityId)
    // Если отправка удалась, стор очистил черновик
    const state = usePostStore.getState()
    if (!state.description && !state.images.length && !state.videos.length && !usePollDraft.getState().open) {
      onPublished?.()
      onClose()
    }
  }

  const message =
    errorCreate || error?.message || (videoRefused ? 'Загрузка видео временно отключена — можно приложить только фото' : '')

  return (
    <Dialog
      title={communityId ? 'Новая запись в сообществе' : 'Новый пост'}
      width={520}
      onClose={onClose}
      busy={loading}
      footer={
        <>
          <span className={cl.counter}>
            {description.length}/{MAX_LENGTH}
          </span>
          <Btn variant='primary' disabled={!canSend} onClick={() => void publish()}>
            {loading ? 'Публикация…' : 'Опубликовать'}
          </Btn>
        </>
      }
    >
      <div
        className={`${cl.composer} ${dragging ? cl.composerDrag : ''}`}
        onDragOver={(e) => {
          e.preventDefault()
          setDragging(true)
        }}
        onDragLeave={(e) => {
          // Уход на дочерний элемент — не уход из окна
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
        }}
        onDrop={onDrop}
      >
        <input
          ref={input}
          type='file'
          multiple
          hidden
          accept={videoUpload ? 'image/*,video/*' : 'image/*'}
          onChange={(e) => {
            if (e.target.files) addFiles(e.target.files)
            e.target.value = ''
          }}
        />
        <input
          ref={audioInput}
          type='file'
          multiple
          hidden
          accept='audio/*'
          onChange={(e) => {
            if (e.target.files) setMusicFiles(e.target.files)
            e.target.value = ''
          }}
        />

        <MentionTextarea
          ref={textarea}
          className={cl.textarea}
          placeholder='Что у вас нового?'
          value={description}
          maxLength={MAX_LENGTH}
          autoFocus
          onChange={(e) => changeText(e.target.value)}
          onValueChange={changeText}
        />

        {hasMedia && (
          <div className={cl.grid}>
            {images.map((image, index) => (
              <div key={`${image.name}-${index}`} className={cl.tile}>
                <img src={imageUrls[index]} alt='' className={cl.tileMedia} />
                <button type='button' className={cl.tileRemove} title='Убрать' aria-label='Убрать' onClick={() => removeImage(image)}>
                  <CloseIcon />
                </button>
              </div>
            ))}
            {videos.map((video, index) => (
              <div key={`${video.name}-${index}`} className={cl.tile}>
                <video src={videoUrls[index]} className={cl.tileMedia} muted preload='metadata' />
                <span className={cl.tileBadge}>
                  <img src={assetUrl('icons/play.svg')} alt='' /> {video.name}
                </span>
                <button type='button' className={cl.tileRemove} title='Убрать' aria-label='Убрать' onClick={() => removeVideo(video)}>
                  <CloseIcon />
                </button>
              </div>
            ))}
            <button type='button' className={`${cl.tile} ${cl.tileAdd}`} onClick={() => input.current?.click()} aria-label='Добавить ещё'>
              <img src={assetUrl('icons/plus.svg')} alt='' />
            </button>
          </div>
        )}

        {images.length > 1 && (
          <div className={cl.layout} role='radiogroup' aria-label='Вид картинок'>
            <span className={cl.layoutLabel}>Вид картинок</span>
            {(
              [
                ['grid', 'Сетка'],
                ['slider', 'Слайдер'],
              ] as const
            ).map(([value, label]) => (
              <button
                key={value}
                type='button'
                role='radio'
                aria-checked={imageLayout === value}
                className={`${cl.layoutOption} ${imageLayout === value ? cl.layoutActive : ''}`}
                onClick={() => setImageLayout(value)}
              >
                {value === 'grid' ? <GridIcon /> : <SliderIcon />}
                {label}
              </button>
            ))}
          </div>
        )}
        {images.length > 0 && <CompressToggle checked={uncompressed} onChange={setUncompressed} files={images} />}

        {(hasMusic || hasPicked) && (
          <div className={cl.tracks}>
            {pickedVideos.map((video) => (
              <div key={`video-${video.id}`} className={cl.track}>
                <img className={cl.trackIcon} src={assetUrl('icons/video.svg')} alt='' />
                <span className={cl.trackName}>{video.title}</span>
                <button type='button' className={cl.trackRemove} title='Убрать' onClick={() => unpickVideo(video.id)}>
                  <DeleteIcon />
                </button>
              </div>
            ))}
            {pickedMusic.map((track) => (
              <div key={`picked-${track.id}`} className={cl.track}>
                <img className={cl.trackIcon} src={assetUrl('icons/note.svg')} alt='' />
                <span className={cl.trackName}>
                  {track.title} <small>{track.artist}</small>
                </span>
                <button type='button' className={cl.trackRemove} title='Убрать' onClick={() => unpickMusic(track.id)}>
                  <DeleteIcon />
                </button>
              </div>
            ))}
            {music.map((file, index) => (
              <div key={`${file.name}-${index}`} className={cl.track}>
                <img className={cl.trackIcon} src={assetUrl('icons/music.svg')} alt='' />
                <span className={cl.trackName}>{file.name}</span>
                <button type='button' className={cl.trackRemove} title='Убрать' onClick={() => removeMusic(file)}>
                  <DeleteIcon />
                </button>
              </div>
            ))}
          </div>
        )}

        <PollEditor />
        {pollDraft.open && pollProblem && <p className={cl.hint}>{pollProblem}</p>}

        {/* Вложения — круглые кнопки с иконками сайта, подписи во всплывающих подсказках */}
        <div className={cl.toolbar} role='toolbar' aria-label='Вложения'>
          <ToolButton icon='photo' label={videoUpload ? 'Фото или видео' : 'Фото'} onClick={() => input.current?.click()} />
          <ToolButton icon='music' label='Загрузить музыку' onClick={() => audioInput.current?.click()} />
          <ToolButton icon='note' label='Из моей музыки' onClick={() => setPicking(true)} />
          <ToolButton icon='video' label='Из моих видео' onClick={() => setPickingVideo(true)} />
          <ToolButton
            icon='poll'
            label={pollDraft.open ? 'Убрать опрос' : 'Опрос'}
            active={pollDraft.open}
            onClick={() => pollDraft.toggle(!pollDraft.open)}
          />
          <span className={cl.emojiWrap}>
            <ToolButton icon='emoji' label='Смайлики' active={emojiOpen} onClick={() => setEmojiOpen((v) => !v)} />
            {emojiOpen && <EmojiPanel onPick={insertEmoji} onClose={() => setEmojiOpen(false)} />}
          </span>
        </div>

        {dragging && (
          <div className={cl.dropOverlay}>
            <img src={assetUrl('icons/add_photo.svg')} alt='' />
            Отпустите, чтобы прикрепить
          </div>
        )}
      </div>

      {message && <FormError>{message}</FormError>}
      {uploadProgress !== null && <UploadProgress percent={uploadProgress} label='Публикация поста' />}
      {pickingVideo && (
        <VideoPicker
          selected={pickedVideos}
          onClose={() => setPickingVideo(false)}
          onDone={(videos) => {
            pickVideos(videos)
            setPickingVideo(false)
          }}
        />
      )}
      {picking && (
        <MusicPicker
          selected={pickedMusic}
          limit={MAX_POST_TRACKS - music.length}
          onClose={() => setPicking(false)}
          onDone={(tracks) => {
            pickMusic(tracks)
            setPicking(false)
          }}
        />
      )}
    </Dialog>
  )
}

const GridIcon = () => (
  <svg width='16' height='16' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2' aria-hidden>
    <rect x='3' y='3' width='18' height='8' rx='1.5' />
    <rect x='3' y='13' width='8' height='8' rx='1.5' />
    <rect x='13' y='13' width='8' height='8' rx='1.5' />
  </svg>
)

const SliderIcon = () => (
  <svg width='16' height='16' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2' aria-hidden>
    <rect x='5' y='4' width='14' height='13' rx='1.5' />
    <circle cx='9' cy='21' r='0.6' fill='currentColor' />
    <circle cx='12' cy='21' r='0.6' fill='currentColor' />
    <circle cx='15' cy='21' r='0.6' fill='currentColor' />
  </svg>
)

/** Круглая кнопка панели вложений: иконка сайта из public/icons. */
const ToolButton = ({
  icon,
  label,
  onClick,
  active = false,
}: {
  icon: string
  label: string
  onClick: () => void
  active?: boolean
}) => (
  <button
    type='button'
    className={`${cl.tool} ${active ? cl.toolActive : ''}`}
    title={label}
    aria-label={label}
    aria-pressed={active}
    onClick={onClick}
  >
    <img src={assetUrl(`icons/${icon}.svg`)} alt='' />
  </button>
)

const CloseIcon = () => (
  <svg width='14' height='14' viewBox='0 0 24 24' fill='none' stroke='currentColor' strokeWidth='2.4' strokeLinecap='round' aria-hidden>
    <path d='M6 6l12 12M18 6 6 18' />
  </svg>
)
