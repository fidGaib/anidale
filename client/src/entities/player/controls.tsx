import { CSSProperties, PointerEvent, RefObject, useState } from 'react'

import { formatMediaTime } from '@/shared/lib/time'

import cl from './bar.module.css'
import { Seekable, usePlayerStore } from './module'

/** Озвучка, субтитры или качество из плейлиста HLS. */
export interface TrackOption {
  id: number
  name: string
}

/** Отрезок серии в секундах: опенинг или эндинг, подсвечивается на полосе прогресса. */
export interface MarkRange {
  start: number
  end: number
}

interface ControlsProps {
  playerRef: RefObject<Seekable>
  toggleFullscreen: () => void
  togglePip: () => void
  /** Панель видна: двигают мышью, пауза или открыто меню. */
  visible: boolean
  fullscreen: boolean
  /** Меню открыли или закрыли: пока оно открыто, панель не прячется. */
  onMenu?: (open: boolean) => void
  audioTracks?: TrackOption[]
  audioTrack?: number
  onAudio?: (id: number) => void
  subtitleTracks?: TrackOption[]
  /** -1 — субтитры выключены */
  subtitleTrack?: number
  onSubtitle?: (id: number) => void
  /** Качества от лучшего к худшему */
  qualities?: TrackOption[]
  /** -1 — автоматически */
  quality?: number
  /** Что сейчас играет в автоматическом режиме: «1080p» */
  autoQualityName?: string
  onQuality?: (id: number) => void
  marks?: MarkRange[]
}

const SKIP_SECONDS = 10
const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

const Icon = ({ d }: { d: string }) => (
  <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden>
    <path d={d} fill='currentColor' />
  </svg>
)
const PLAY = 'M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z'
const PAUSE = 'M7 5h3.5v14H7zM13.5 5H17v14h-3.5z'
const BACK =
  'M12 5V2L7 6l5 4V7a6 6 0 1 1-6 6H4a8 8 0 1 0 8-8zm-1.6 10.5V11.3l-1.2.4v-.8l2-.7h.1v5.3zm3.3.1c-1 0-1.6-.8-1.6-2v-.6c0-1.3.6-2 1.6-2s1.6.7 1.6 2v.6c0 1.2-.6 2-1.6 2zm0-.8c.4 0 .7-.4.7-1.2v-.6c0-.8-.3-1.2-.7-1.2s-.7.4-.7 1.2v.6c0 .8.3 1.2.7 1.2z'
const FORWARD =
  'M12 5V2l5 4-5 4V7a6 6 0 1 0 6 6h2a8 8 0 1 1-8-8zm-1.6 10.5V11.3l-1.2.4v-.8l2-.7h.1v5.3zm3.3.1c-1 0-1.6-.8-1.6-2v-.6c0-1.3.6-2 1.6-2s1.6.7 1.6 2v.6c0 1.2-.6 2-1.6 2zm0-.8c.4 0 .7-.4.7-1.2v-.6c0-.8-.3-1.2-.7-1.2s-.7.4-.7 1.2v.6c0 .8.3 1.2.7 1.2z'
const VOLUME =
  'M4 9v6h4l5 4V5L8 9zm12.5 3A4.5 4.5 0 0 0 14 8v8a4.5 4.5 0 0 0 2.5-4zM14 3.2v2.1a7 7 0 0 1 0 13.4v2.1a9 9 0 0 0 0-17.6z'
const MUTED =
  'M4 9v6h4l5 4V5L8 9zm15.6 3 2.1-2.1-1.4-1.4-2.1 2.1-2.1-2.1-1.4 1.4 2.1 2.1-2.1 2.1 1.4 1.4 2.1-2.1 2.1 2.1 1.4-1.4z'
const SETTINGS =
  'M19.4 13a7.6 7.6 0 0 0 0-2l2.1-1.6-2-3.5-2.5 1a7.3 7.3 0 0 0-1.7-1L15 3.3h-4l-.4 2.6a7.3 7.3 0 0 0-1.7 1l-2.5-1-2 3.5L6.6 11a7.6 7.6 0 0 0 0 2l-2.1 1.6 2 3.5 2.5-1a7.3 7.3 0 0 0 1.7 1l.3 2.6h4l.4-2.6a7.3 7.3 0 0 0 1.7-1l2.5 1 2-3.5zM13 15.5a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7z'
const SUBTITLES =
  'M4 5h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zm1 9v2h8v-2zm10 0v2h4v-2zM5 10v2h4v-2zm6 0v2h8v-2z'
const PIP = 'M3 5h18a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1zm1 2v10h16V7zm8 4h7v5h-7z'
const FULL = 'M4 4h6v2H6v4H4zm10 0h6v6h-2V6h-4zM4 14h2v4h4v2H4zm14 4v-4h2v6h-6v-2z'
const EXIT_FULL = 'M8 4h2v6H4V8h4zm6 0h2v4h4v2h-6zM4 14h6v6H8v-4H4zm10 0h6v2h-4v4h-2z'

type Menu = 'settings' | 'subtitles' | null

/**
 * Панель плеера серий в том же стиле, что плеер видео пользователей: полоса прогресса с загруженным,
 * отметками опенинга и эндинга и временем под курсором, внизу — кнопки, справа — меню качества,
 * озвучки и скорости, субтитры, картинка в картинке и полный экран.
 */
export const ControlsVideo = ({
  playerRef,
  toggleFullscreen,
  togglePip,
  visible,
  fullscreen,
  onMenu,
  audioTracks = [],
  audioTrack = -1,
  onAudio,
  subtitleTracks = [],
  subtitleTrack = -1,
  onSubtitle,
  qualities = [],
  quality = -1,
  autoQualityName,
  onQuality,
  marks = [],
}: ControlsProps) => {
  const onVolumeInput = usePlayerStore((store) => store.onVolumeInput)
  const togglePlay = usePlayerStore((store) => store.togglePlay)
  const seekPlayer = usePlayerStore((store) => store.seekPlayer)
  const toggleMute = usePlayerStore((store) => store.toggleMute)
  const setRate = usePlayerStore((store) => store.setRate)
  const loadedSeconds = usePlayerStore((store) => store.loadedSeconds)
  const playedSeconds = usePlayerStore((store) => store.playedSeconds)
  const duration = usePlayerStore((store) => store.duration)
  const playing = usePlayerStore((store) => store.playing)
  const buffering = usePlayerStore((store) => store.buffering)
  const volume = usePlayerStore((store) => store.volume)
  const muted = usePlayerStore((store) => store.muted)
  const playbackRate = usePlayerStore((store) => store.playbackRate)

  const [menu, setMenuState] = useState<Menu>(null)
  const [scrub, setScrub] = useState<number | null>(null)
  const [hover, setHover] = useState<{ x: number; time: number } | null>(null)

  const setMenu = (next: Menu) => {
    setMenuState(next)
    onMenu?.(next !== null)
  }

  // Длительность приходит от плеера; до неё перемотка ограничена загруженным фрагментом
  const total = duration || loadedSeconds
  const seek = (seconds: number) => seekPlayer(Math.min(Math.max(seconds, 0), total), playerRef)

  const ratioAt = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    return Math.min(Math.max((e.clientX - rect.left) / rect.width, 0), 1)
  }

  const shown = scrub ?? playedSeconds
  const percent = (seconds: number) => (total ? `${Math.min((seconds / total) * 100, 100)}%` : '0%')
  const level = muted ? 0 : volume
  const qualityLabel = quality === -1 ? autoQualityName : qualities.find((q) => q.id === quality)?.name

  return (
    <>
      {/* Клик по картинке — пауза, двойной — полный экран; на паузе посередине большая кнопка */}
      <div
        className={cl.surface}
        onClick={() => (menu ? setMenu(null) : togglePlay())}
        onDoubleClick={toggleFullscreen}
      />
      {!playing && !buffering && (
        <button type='button' className={cl.bigPlay} onClick={togglePlay} aria-label='Смотреть'>
          <Icon d={PLAY} />
        </button>
      )}

      <div className={`${cl.bar} ${visible || menu ? '' : cl.hidden}`}>
        <div
          className={cl.track}
          role='slider'
          aria-label='Позиция в серии'
          aria-valuemin={0}
          aria-valuemax={Math.round(total)}
          aria-valuenow={Math.round(shown)}
          onPointerDown={(e) => {
            e.currentTarget.setPointerCapture(e.pointerId)
            setScrub(ratioAt(e) * total)
          }}
          onPointerMove={(e) => {
            const ratio = ratioAt(e)
            setHover({ x: ratio * 100, time: ratio * total })
            if (scrub !== null) setScrub(ratio * total)
          }}
          onPointerUp={(e) => {
            if (scrub !== null) seek(ratioAt(e) * total)
            setScrub(null)
          }}
          onPointerLeave={() => setHover(null)}
        >
          <span className={cl.loaded} style={{ width: percent(loadedSeconds) }} />
          {marks.map((m) => (
            <span
              key={`${m.start}-${m.end}`}
              className={cl.mark}
              style={{ left: percent(m.start), width: `calc(${percent(m.end)} - ${percent(m.start)})` }}
            />
          ))}
          <span className={cl.played} style={{ width: percent(shown) }} />
          <span className={cl.knob} style={{ left: percent(shown) }} />
          {hover && total > 0 && (
            <span className={cl.hoverTime} style={{ left: `${hover.x}%` }}>
              {formatMediaTime(hover.time)}
            </span>
          )}
        </div>

        <div className={cl.row}>
          <button
            type='button'
            className={cl.button}
            onClick={togglePlay}
            title={playing ? 'Пауза (пробел)' : 'Смотреть (пробел)'}
          >
            <Icon d={playing ? PAUSE : PLAY} />
          </button>
          <button
            type='button'
            className={cl.button}
            onClick={() => seek(playedSeconds - SKIP_SECONDS)}
            title='Назад на 10 с (←)'
          >
            <Icon d={BACK} />
          </button>
          <button
            type='button'
            className={cl.button}
            onClick={() => seek(playedSeconds + SKIP_SECONDS)}
            title='Вперёд на 10 с (→)'
          >
            <Icon d={FORWARD} />
          </button>
          <div className={cl.volume}>
            <button
              type='button'
              className={cl.button}
              onClick={toggleMute}
              aria-label={muted ? 'Включить звук' : 'Выключить звук'}
              title={muted ? 'Включить звук (M)' : 'Выключить звук (M)'}
            >
              <Icon d={level === 0 ? MUTED : VOLUME} />
            </button>
            <input
              type='range'
              className={cl.volumeRange}
              onChange={onVolumeInput}
              min={0}
              max={1}
              step={0.05}
              value={level}
              aria-label='Громкость'
              style={{ '--fill': `${level * 100}%` } as CSSProperties}
            />
          </div>
          <span className={cl.time}>
            {formatMediaTime(shown)} / {formatMediaTime(duration)}
          </span>
          <span className={cl.spacer} />

          {subtitleTracks.length > 0 && (
            <button
              type='button'
              className={`${cl.button} ${menu === 'subtitles' ? cl.buttonActive : ''} ${
                subtitleTrack >= 0 ? cl.on : ''
              }`}
              onClick={() => setMenu(menu === 'subtitles' ? null : 'subtitles')}
              title='Субтитры'
              aria-label='Субтитры'
            >
              <Icon d={SUBTITLES} />
            </button>
          )}
          <button
            type='button'
            className={`${cl.button} ${menu === 'settings' ? cl.buttonActive : ''}`}
            onClick={() => setMenu(menu === 'settings' ? null : 'settings')}
            title='Качество, озвучка и скорость'
            aria-label='Настройки'
          >
            <Icon d={SETTINGS} />
            {qualities.length > 1 && qualityLabel && <span className={cl.qualityBadge}>{qualityLabel}</span>}
          </button>
          <button
            type='button'
            className={cl.button}
            onClick={togglePip}
            title='Картинка в картинке'
            aria-label='Картинка в картинке'
          >
            <Icon d={PIP} />
          </button>
          <button
            type='button'
            className={cl.button}
            onClick={toggleFullscreen}
            title={fullscreen ? 'Выйти из полноэкранного режима (F)' : 'На весь экран (F)'}
            aria-label='На весь экран'
          >
            <Icon d={fullscreen ? EXIT_FULL : FULL} />
          </button>
        </div>
      </div>

      {menu === 'subtitles' && (
        <div className={cl.menu} role='menu'>
          <div className={cl.menuTitle}>Субтитры</div>
          <MenuItem active={subtitleTrack === -1} onClick={() => onSubtitle?.(-1)}>
            Выключены
          </MenuItem>
          {subtitleTracks.map((track) => (
            <MenuItem key={track.id} active={subtitleTrack === track.id} onClick={() => onSubtitle?.(track.id)}>
              {track.name}
            </MenuItem>
          ))}
        </div>
      )}

      {menu === 'settings' && (
        <div className={cl.menu} role='menu'>
          {qualities.length > 1 && (
            <>
              <div className={cl.menuTitle}>Качество</div>
              <MenuItem active={quality === -1} onClick={() => onQuality?.(-1)}>
                Авто{quality === -1 && autoQualityName ? ` · ${autoQualityName}` : ''}
              </MenuItem>
              {qualities.map((q) => (
                <MenuItem key={q.id} active={quality === q.id} onClick={() => onQuality?.(q.id)}>
                  {q.name}
                  {parseInt(q.name) >= 1080 ? <span className={cl.hd}>HD</span> : null}
                </MenuItem>
              ))}
            </>
          )}
          {audioTracks.length > 1 && (
            <>
              <div className={cl.menuTitle}>Озвучка</div>
              {audioTracks.map((track) => (
                <MenuItem key={track.id} active={audioTrack === track.id} onClick={() => onAudio?.(track.id)}>
                  {track.name}
                </MenuItem>
              ))}
            </>
          )}
          <div className={cl.menuTitle}>Скорость</div>
          <div className={cl.speeds}>
            {RATES.map((rate) => (
              <button
                key={rate}
                type='button'
                className={`${cl.speed} ${playbackRate === rate ? cl.speedActive : ''}`}
                onClick={() => setRate(rate)}
              >
                {rate}×
              </button>
            ))}
          </div>
        </div>
      )}
    </>
  )
}

const MenuItem = ({
  active,
  onClick,
  children,
}: {
  active: boolean
  onClick: () => void
  children: React.ReactNode
}) => (
  <button
    type='button'
    role='menuitemradio'
    aria-checked={active}
    className={`${cl.menuItem} ${active ? cl.menuItemActive : ''}`}
    onClick={onClick}
  >
    {children}
  </button>
)
