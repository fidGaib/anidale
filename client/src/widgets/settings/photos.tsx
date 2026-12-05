import { useMutation } from '@apollo/client'
import { useEffect, useState } from 'react'
import Dropzone from 'react-dropzone'

import { useRefreshStore } from '@/entities/session'
import { AvatarEditor } from '@/features/avatar-editor'
import { useSettingsStore } from '@/features/settings/module'
import { updateUserQuery } from '@/shared/graphql/documents/auth'
import { UPDATE_COVER } from '@/shared/graphql/documents/users'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import { EditorActions, SectionCard, SettingRow } from './row'
import type { ProfileData } from './types'
import cl from './ui.module.css'

const IMAGE_TYPES = { 'image/*': ['.jpeg', '.jpg', '.png', '.gif', '.webp'] }

// useSrcAvatar — обычная функция, не хук; отдельное имя, чтобы звать её из обработчиков
const imageSrc = (path: string) => useSrcAvatar(path)

/** Зона «перетащите или выберите файл». */
const Drop = ({ onFile, text }: { onFile: (file: File) => void; text: string }) => {
  const validateFile = useSettingsStore((state) => state.validateFile)
  const handleDrop = async (files: File[]) => {
    if (!files.length) return
    useSettingsStore.setState({ errorAvatar: '' })
    if (await validateFile(files)) onFile(files[0])
  }
  return (
    <Dropzone onDrop={handleDrop} accept={IMAGE_TYPES}>
      {({ getRootProps, getInputProps, isDragActive }) => (
        <div {...getRootProps()} className={`${cl.drop} ${isDragActive ? cl.dropActive : ''}`}>
          <input {...getInputProps()} />
          <img src='/icons/add_photo.svg' alt='' />
          <span>{text}</span>
          <small>JPG, PNG, GIF или WEBP</small>
        </div>
      )}
    </Dropzone>
  )
}

/** Раздел «Фото и обложка». */
export const PhotosSection = ({ user }: { user?: ProfileData }) => {
  const [editing, setEditing] = useState<'avatar' | 'cover' | null>(null)
  const me = useRefreshStore((state) => state.refreshData)
  const [uploadedCover, setUploadedCover] = useState('')
  const avatar = useSrcAvatar(me.avatar ?? '')
  const storedCover = useSrcAvatar(user?.backgroundImage ?? '')
  const cover = uploadedCover || storedCover
  const open = (what: 'avatar' | 'cover') => {
    useSettingsStore.setState({ errorAvatar: '' })
    setEditing(what)
  }

  return (
    <SectionCard title='Фото и обложка' note='Фотография видна рядом с вашими постами и сообщениями, обложка — в шапке профиля.'>
      <SettingRow
        label='Фотография профиля'
        value={avatar ? <img className={cl.thumbAvatar} src={avatar} alt='Текущая фотография' /> : ''}
        open={editing === 'avatar'}
        onEdit={() => open('avatar')}
      >
        <AvatarForm onDone={() => setEditing(null)} />
      </SettingRow>
      <SettingRow
        label='Обложка профиля'
        value={cover ? <span className={cl.thumbCover} style={{ backgroundImage: `url(${cover})` }} /> : ''}
        hint={cover ? undefined : 'Обложка пока не загружена'}
        open={editing === 'cover'}
        onEdit={() => open('cover')}
      >
        <CoverForm
          onDone={(path) => {
            if (path) setUploadedCover(imageSrc(path))
            setEditing(null)
          }}
        />
      </SettingRow>
    </SectionCard>
  )
}

const AvatarForm = ({ onDone }: { onDone: () => void }) => {
  const [image, setImage] = useState<File | null>(null)
  const errorInStore = useSettingsStore((state) => state.errorAvatar)
  const setRefreshData = useRefreshStore((state) => state.setRefreshData)
  const [updateUser, { error, loading }] = useMutation(updateUserQuery)

  // Миниатюру готовит полноэкранный редактор (как в профиле): сдвиг, масштаб и поворот пальцами или мышью
  const upload = async (file: File) => {
    try {
      const res = await updateUser({ variables: { avatar: file }, fetchPolicy: 'network-only' })
      const path = res.data?.updateUser?.avatar
      if (path) setRefreshData({ avatar: path })
      setImage(null)
      onDone()
    } catch (e) {
      return e instanceof Error ? e.message : 'Не удалось сохранить фото'
    }
  }

  return (
    <>
      <Drop onFile={setImage} text='Выберите фотографию или перетащите её сюда' />
      {image && <AvatarEditor file={image} busy={loading} onDone={upload} onCancel={() => setImage(null)} />}
      <FormError>{error?.message || errorInStore}</FormError>
      <div className={cl.editorActions}>
        <Btn onClick={onDone}>Отмена</Btn>
      </div>
    </>
  )
}

const CoverForm = ({ onDone }: { onDone: (path?: string) => void }) => {
  const errorInStore = useSettingsStore((state) => state.errorAvatar)
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState('')
  const [updateCover, { loading, error }] = useMutation(UPDATE_COVER)

  useEffect(() => () => {
    if (preview) URL.revokeObjectURL(preview)
  }, [preview])

  const pick = (picked: File) => {
    setFile(picked)
    setPreview(URL.createObjectURL(picked))
  }

  const save = async () => {
    if (!file) return
    try {
      const result = await updateCover({ variables: { backgroundImage: file } })
      onDone(result.data?.updateUser?.backgroundImage ?? undefined)
    } catch {
      // Текст ошибки берём из состояния мутации
    }
  }

  return (
    <>
      {!file ? (
        <Drop onFile={pick} text='Выберите обложку или перетащите её сюда' />
      ) : (
        <div className={cl.coverPreview} style={{ backgroundImage: `url(${preview})` }} />
      )}
      <p className={cl.controlHint}>Лучше всего смотрится широкая картинка, примерно 3 : 1.</p>
      <FormError>{error?.message || errorInStore}</FormError>
      <EditorActions onSave={save} onCancel={() => onDone()} disabled={!file} loading={loading} />
    </>
  )
}
