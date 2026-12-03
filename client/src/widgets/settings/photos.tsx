import { useMutation } from '@apollo/client'
import { type CSSProperties, useEffect, useRef, useState } from 'react'
import AvatarEditor from 'react-avatar-editor'
import Dropzone from 'react-dropzone'

import { useRefreshStore } from '@/entities/session'
import { useSettingsStore } from '@/features/settings/module'
import { updateUserQuery } from '@/shared/graphql/documents/auth'
import { UPDATE_COVER } from '@/shared/graphql/documents/users'
import { useSrcAvatar } from '@/shared/hooks/useSrcAvatar'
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
  const [scale, setScale] = useState(1)
  const [rotate, setRotate] = useState(0)
  const editorRef = useRef<AvatarEditor>(null)
  const errorInStore = useSettingsStore((state) => state.errorAvatar)
  const setRefreshData = useRefreshStore((state) => state.setRefreshData)
  const [updateUser, { data, error, loading }] = useMutation(updateUserQuery)
  // Редактор на узком экране меньше, чтобы не вылезал за карточку
  const narrow = typeof window !== 'undefined' && window.innerWidth < 480
  const size = narrow ? 200 : 250
  const border = narrow ? 25 : 40

  useEffect(() => {
    if (data?.updateUser && data.updateUser.avatar !== null) {
      setRefreshData({ avatar: data.updateUser.avatar })
      onDone()
    }
  }, [data])

  const save = () => {
    if (!editorRef.current) return
    const canvas = editorRef.current.getImageScaledToCanvas()
    canvas.toBlob((blob) => {
      if (!blob) return
      const file = new File([blob], 'avatar', { type: blob.type, lastModified: Date.now() })
      updateUser({ variables: { avatar: file }, fetchPolicy: 'network-only' }).catch(() => {
        // Текст ошибки берём из состояния мутации
      })
    })
  }

  return (
    <>
      {!image ? (
        <Drop onFile={setImage} text='Выберите фотографию или перетащите её сюда' />
      ) : (
        <div className={cl.avatarEditor}>
          <AvatarEditor
            ref={editorRef}
            image={image}
            width={size}
            height={size}
            border={border}
            borderRadius={size / 2}
            color={[0, 0, 0, 0.6]}
            scale={scale}
            rotate={rotate}
          />
          <div className={cl.sliders}>
            <label>
              Масштаб
              <input
                type='range'
                value={scale}
                min={1}
                max={5}
                step={0.1}
                style={{ '--range-pct': `${((scale - 1) / 4) * 100}%` } as CSSProperties}
                onChange={(e) => setScale(parseFloat(e.target.value))}
              />
            </label>
            <label>
              Поворот
              <input
                type='range'
                value={rotate}
                min={0}
                max={360}
                style={{ '--range-pct': `${(rotate / 360) * 100}%` } as CSSProperties}
                onChange={(e) => setRotate(parseInt(e.target.value, 10))}
              />
            </label>
          </div>
        </div>
      )}
      <FormError>{error?.message || errorInStore}</FormError>
      <EditorActions onSave={save} onCancel={onDone} disabled={!image} loading={loading} />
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
