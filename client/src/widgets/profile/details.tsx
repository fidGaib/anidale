import { useState } from 'react'
import { Link } from 'react-router-dom'

import { assetUrl } from '@/shared/config'
import { RichText } from '@/shared/ui/rich-text'

import { DetailRow } from './details-model'
import cl from './details.module.css'

interface Props {
  rows: DetailRow[]
  isOwn: boolean
}

/** Раскрывающийся блок подробной информации в карточке профиля: стрелка по центру карточки. */
export const ProfileDetails = ({ rows, isOwn }: Props) => {
  const [open, setOpen] = useState(false)
  if (!rows.length && !isOwn) return null

  return (
    <div className={cl.wrap}>
      <button
        type='button'
        className={cl.toggle}
        aria-expanded={open}
        aria-label={open ? 'Скрыть подробную информацию' : 'Подробнее'}
        title={open ? 'Скрыть подробную информацию' : 'Подробнее'}
        onClick={() => setOpen((value) => !value)}
      >
        <img className={`${cl.arrow} ${open ? cl.arrowOpen : ''}`} src={assetUrl('icons/chevron_down.svg')} alt='' />
      </button>
      {open && (
        <dl className={cl.list}>
          {rows.map((row) => (
            <div key={row.key} className={cl.row}>
              <dt>{row.label}</dt>
              <dd>
                {row.link ? (
                  <a href={row.link} target='_blank' rel='noopener noreferrer nofollow'>
                    {row.value}
                  </a>
                ) : row.key === 'about' ? (
                  <RichText text={row.value} />
                ) : (
                  row.value
                )}
              </dd>
            </div>
          ))}
          {!rows.length && <p className={cl.empty}>Вы ещё ничего не рассказали о себе.</p>}
          {isOwn && (
            <Link to='/settings' className={cl.edit}>
              {rows.length ? 'Изменить' : 'Заполнить профиль'}
            </Link>
          )}
        </dl>
      )}
    </div>
  )
}
