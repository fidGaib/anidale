import type Hls from 'hls.js'
import { KeyboardEvent, PointerEvent, useCallback, useEffect, useRef, useState } from 'react'

import { storageUrl } from '@/shared/config'
import { formatMediaTime } from '@/shared/lib/time'
import { qualityHeight } from '@/shared/lib/video-source'

import cl from './ui.module.css'

interface Props {
  /** Путь в хранилище: плейлист HLS (.m3u8) или mp4. */
  src: string
  /** Запасной mp4: если HLS не заиграл (нет AV1, старый браузер), играет он. */
  fallback?: string
  autoPlay?: boolean
  className?: string
}

interface Quality {
  /** Номер уровня в hls.js. */
  level: number
  /** Короткая сторона кадра: 1080, 720, 480. */
  height: number
}

const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 2]
const HIDE_AFTER = 2500
const VOLUME_KEY = 'anidale:video:volume'
const QUALITY_KEY = 'anidale:video:quality'

const readPref = (key: string) => {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}
const writePref = (key: string, value: string) => {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // Без localStorage выбор просто не запоминается
  }
}

const isHls = (src: string) => /\.m3u8($|\?)/.test(src)

const Icon = ({ d }: { d: string }) => (
  <svg viewBox='0 0 24 24' width='22' height='22' aria-hidden>
    <path d={d} fill='currentColor' />
  </svg>
)
const PLAY = 'M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z'
const PAUSE = 'M7 5h3.5v14H7zM13.5 5H17v14h-3.5z'
const VOLUME =
  'M4 9v6h4l5 4V5L8 9zm12.5 3A4.5 4.5 0 0 0 14 8v8a4.5 4.5 0 0 0 2.5-4zM14 3.2v2.1a7 7 0 0 1 0 13.4v2.1a9 9 0 0 0 0-17.6z'
const MUTED =
  'M4 9v6h4l5 4V5L8 9zm15.6 3 2.1-2.1-1.4-1.4-2.1 2.1-2.1-2.1-1.4 1.4 2.1 2.1-2.1 2.1 1.4 1.4 2.1-2.1 2.1 2.1 1.4-1.4z'
const SETTINGS =
  'M19.4 13a7.6 7.6 0 0 0 0-2l2.1-1.6-2-3.5-2.5 1a7.3 7.3 0 0 0-1.7-1L15 3.3h-4l-.4 2.6a7.3 7.3 0 0 0-1.7 1l-2.5-1-2 3.5L6.6 11a7.6 7.6 0 0 0 0 2l-2.1 1.6 2 3.5 2.5-1a7.3 7.3 0 0 0 1.7 1l.3 2.6h4l.4-2.6a7.3 7.3 0 0 0 1.7-1l2.5 1 2-3.5zM13 15.5a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7z'
const FULL = 'M4 4h6v2H6v4H4zm10 0h6v6h-2V6h-4zM4 14h2v4h4v2H4zm14 4v-4h2v6h-6v-2z'
const EXIT_FULL = 'M8 4h2v6H4V8h4zm6 0h2v4h4v2h-6zM4 14h6v6H8v-4H4zm10 0h6v2h-4v4h-2z'

/**
 * Минималистичный плеер видео пользователей: свои кнопки поверх <video>, лестница качеств из HLS
 * (Авто / 1080p / 720p / 480p), скорость, полноэкранный режим и клавиши: пробел, ← →, ↑ ↓, F, M.
 * HLS играет через hls.js (грузится отдельным чанком); не вышло — тихо переключается на запасной mp4.
 */
export const VideoPlayer = ({ src, fallback, autoPlay = false, className = '' }: Props) => {
  const rootRef = useRef<HTMLDivElement>(null)
  const videoRef = useRef<HTMLVideoElement>(null)
  const hlsRef = useRef<Hls | null>(null)
  const hideTimer = useRef<number | undefined>(undefined)

  const [current, setCurrent] = useState(src)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [started, setStarted] = useState(false)
  const [waiting, setWaiting] = useState(false)
  const [time, setTime] = useState(0)
  const [duration, setDuration] = useState(0)
  const [buffered, setBuffered] = useState(0)
  const [volume, setVolume] = useState(() => {
    const saved = Number(readPref(VOLUME_KEY))
    return Number.isFinite(saved) && saved > 0 && saved <= 1 ? saved : 1
  })
  const [muted, setMuted] = useState(false)
  const [speed, setSpeed] = useState(1)
  const [qualities, setQualities] = useState<Quality[]>([])
  /** Выбранный уровень; -1 — автоматически. */
  const [level, setLevel] = useState(-1)
  /** Уровень, который сейчас играет (для подписи «Авто · 720p»). */
  const [playingLevel, setPlayingLevel] = useState(-1)
  const [menu, setMenu] = useState(false)
  const [controls, setControls] = useState(true)
  const [fullscreen, setFullscreen] = useState(false)
  const [scrub, setScrub] = useState<number | null>(null)
  const [hover, setHover] = useState<{ x: number; time: number } | null>(null)

  useEffect(() => {
    setCurrent(src)
    setFailed(false)
  }, [src])

  /** Не заиграло: сначала запасной mp4, потом сообщение об ошибке. */
  const fail = useCallback(() => {
    if (fallback && current !== fallback) setCurrent(fallback)
    else setFailed(true)
  }, [current, fallback])

  // Источник: HLS через hls.js или сам браузер (Safari играет HLS без MSE), mp4 — напрямую
  useEffect(() => {
    const video = videoRef.current
    if (!video || !current) return
    const url = storageUrl(current)
    setQualities([])
    setLevel(-1)
    let cancelled = false
    if (!isHls(current)) {
      video.src = url
      return
    }
    import('hls.js')
      .then(({ default: HlsClass }) => {
        if (cancelled) return
        if (!HlsClass.isSupported()) {
          if (video.canPlayType('application/vnd.apple.mpegurl')) video.src = url
          else fail()
          return
        }
        const hls = new HlsClass({ capLevelToPlayerSize: false })
        hlsRef.current = hls
        hls.on(HlsClass.Events.MANIFEST_PARSED, () => {
          const list = hls.levels
            .map((l, i) => ({ level: i, height: qualityHeight(Math.min(l.height, l.width) || l.height) }))
            .sort((a, b) => b.height - a.height)
          setQualities(list)
          const preferred = Number(readPref(QUALITY_KEY))
          const match = list.find((q) => q.height === preferred)
          if (match) {
            hls.currentLevel = match.level
            setLevel(match.level)
          }
        })
        hls.on(HlsClass.Events.LEVEL_SWITCHED, (_e, data) => setPlayingLevel(data.level))
        hls.on(HlsClass.Events.ERROR, (_e, data) => {
          if (!data.fatal) return
          hls.destroy()
          hlsRef.current = null
          fail()
        })
        hls.loadSource(url)
        hls.attachMedia(video)
      })
      .catch(fail)
    return () => {
      cancelled = true
      hlsRef.current?.destroy()
      hlsRef.current = null
    }
  }, [current, attempt, fail])

  useEffect(() => {
    const video = videoRef.current
    if (!video) return
    video.volume = volume
    video.muted = muted
  }, [volume, muted])

  useEffect(() => {
    if (videoRef.current) videoRef.current.playbackRate = speed
  }, [speed])

  useEffect(() => {
    const onChange = () => setFullscreen(document.fullscreenElement === rootRef.current)
    document.addEventListener('fullscreenchange', onChange)
    return () => document.removeEventListener('fullscreenchange', onChange)
  }, [])

  useEffect(() => () => window.clearTimeout(hideTimer.current), [])

  /** Кнопки видны, пока двигают мышью; на паузе и с открытым меню не прячутся. */
  const wake = useCallback(() => {
    setControls(true)
    window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => setControls(false), HIDE_AFTER)
  }, [])

  const toggle = useCallback(() => {
    const video = videoRef.current
    if (!video) return
    if (video.paused) void video.play().catch(() => undefined)
    else video.pause()
  }, [])

  const seekTo = (seconds: number) => {
    const video = videoRef.current
    if (!video || !Number.isFinite(video.duration)) return
    video.currentTime = Math.min(Math.max(seconds, 0), video.duration)
    setTime(video.currentTime)
  }

  const toggleFullscreen = () => {
    const root = rootRef.current
    const video = videoRef.current as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null
    if (document.fullscreenElement) void document.exitFullscreen()
    else if (root?.requestFullscreen) void root.requestFullscreen().catch(() => undefined)
    else video?.webkitEnterFullscreen?.() // iPhone: только сам <video>
  }

  const changeVolume = (value: number) => {
    const next = Math.min(Math.max(value, 0), 1)
    setVolume(next)
    setMuted(next === 0)
    if (next > 0) writePref(VOLUME_KEY, String(next))
  }

  const pickLevel = (next: number) => {
    const hls = hlsRef.current
    if (!hls) return
    // currentLevel переключает сразу (сбрасывает буфер), -1 возвращает автоподбор по скорости сети
    hls.currentLevel = next
    setLevel(next)
    const chosen = qualities.find((q) => q.level === next)
    writePref(QUALITY_KEY, chosen ? String(chosen.height) : 'auto')
  }

  const onKey = (e: KeyboardEvent) => {
    const key = e.key.toLowerCase()
    const video = videoRef.current
    if (!video) return
    if (key === ' ' || key === 'k') toggle()
    else if (key === 'arrowleft') seekTo(video.currentTime - 5)
    else if (key === 'arrowright') seekTo(video.currentTime + 5)
    else if (key === 'arrowup') changeVolume(volume + 0.1)
    else if (key === 'arrowdown') changeVolume(volume - 0.1)
    else if (key === 'f' || key === 'а') toggleFullscreen()
    else if (key === 'm' || key === 'ь') setMuted((m) => !m)
    else return
    e.preventDefault()
    e.stopPropagation()
    wake()
  }

  const ratioAt = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    return Math.min(Math.max((e.clientX - rect.left) / rect.width, 0), 1)
  }

  const shown = scrub ?? time
  const progress = duration ? (shown / duration) * 100 : 0
  const loaded = duration ? (buffered / duration) * 100 : 0
  const autoLabel = qualities.find((q) => q.level === playingLevel)?.height
  const qualityLabel =
    level === -1
      ? autoLabel
        ? `Авто · ${autoLabel}p`
        : 'Авто'
      : `${qualities.find((q) => q.level === level)?.height}p`
  const visible = controls || !playing || menu

  if (failed) {
    return (
      <div className={`${cl.player} ${cl.error} ${className}`}>
        <span>Не удалось загрузить видео</span>
        <button
          type='button'
          className={cl.retry}
          onClick={() => {
            setFailed(false)
            setCurrent(src)
            setAttempt((n) => n + 1)
          }}
        >
          Повторить
        </button>
      </div>
    )
  }

  return (
    <div
      ref={rootRef}
      className={`${cl.player} ${visible ? '' : cl.idle} ${className}`}
      tabIndex={0}
      onKeyDown={onKey}
      onMouseMove={wake}
      onMouseLeave={() => playing && !menu && setControls(false)}
    >
      <video
        key={attempt}
        ref={videoRef}
        className={cl.video}
        autoPlay={autoPlay}
        playsInline
        preload='metadata'
        onClick={() => {
          if (menu) return setMenu(false)
          toggle()
        }}
        onDoubleClick={toggleFullscreen}
        onPlay={() => {
          setPlaying(true)
          setStarted(true)
          wake()
        }}
        onPause={() => setPlaying(false)}
        onWaiting={() => setWaiting(true)}
        onPlaying={() => setWaiting(false)}
        onCanPlay={() => setWaiting(false)}
        onTimeUpdate={(e) => setTime(e.currentTarget.currentTime)}
        onDurationChange={(e) => setDuration(e.currentTarget.duration)}
        onLoadedMetadata={(e) => setDuration(e.currentTarget.duration)}
        onProgress={(e) => {
          const ranges = e.currentTarget.buffered
          if (ranges.length) setBuffered(ranges.end(ranges.length - 1))
        }}
        onError={() => {
          // У HLS ошибки приходят через hls.js; здесь — mp4 и родной HLS Safari
          if (!hlsRef.current) fail()
        }}
      />

      {waiting && playing && <span className={cl.spinner} />}
      {!playing && !waiting && (
        <button type='button' className={cl.bigPlay} onClick={toggle} aria-label='Смотреть'>
          <Icon d={PLAY} />
        </button>
      )}

      <div className={cl.bar} onClick={(e) => e.stopPropagation()}>
        <div
          className={cl.track}
          onPointerDown={(e) => {
            e.currentTarget.setPointerCapture(e.pointerId)
            setScrub(ratioAt(e) * duration)
          }}
          onPointerMove={(e) => {
            const ratio = ratioAt(e)
            setHover({ x: ratio * 100, time: ratio * duration })
            if (scrub !== null) setScrub(ratio * duration)
          }}
          onPointerUp={(e) => {
            if (scrub !== null) seekTo(ratioAt(e) * duration)
            setScrub(null)
          }}
          onPointerLeave={() => setHover(null)}
        >
          <span className={cl.loaded} style={{ width: `${loaded}%` }} />
          <span className={cl.played} style={{ width: `${progress}%` }} />
          <span className={cl.knob} style={{ left: `${progress}%` }} />
          {hover && duration > 0 && (
            <span className={cl.hoverTime} style={{ left: `${hover.x}%` }}>
              {formatMediaTime(hover.time)}
            </span>
          )}
        </div>

        <div className={cl.row}>
          <button type='button' className={cl.button} onClick={toggle} title={playing ? 'Пауза (K)' : 'Смотреть (K)'}>
            <Icon d={playing ? PAUSE : PLAY} />
          </button>
          <div className={cl.volume}>
            <button
              type='button'
              className={cl.button}
              onClick={() => setMuted((m) => !m)}
              title={muted ? 'Включить звук (M)' : 'Выключить звук (M)'}
            >
              <Icon d={muted || volume === 0 ? MUTED : VOLUME} />
            </button>
            <input
              type='range'
              className={cl.volumeRange}
              min={0}
              max={1}
              step={0.05}
              value={muted ? 0 : volume}
              onChange={(e) => changeVolume(Number(e.target.value))}
              aria-label='Громкость'
              style={{ '--fill': `${(muted ? 0 : volume) * 100}%` } as React.CSSProperties}
            />
          </div>
          <span className={cl.time}>
            {formatMediaTime(shown)} / {formatMediaTime(duration)}
          </span>
          <span className={cl.spacer} />

          <div className={cl.settings}>
            <button
              type='button'
              className={`${cl.button} ${menu ? cl.buttonActive : ''}`}
              onClick={() => setMenu((m) => !m)}
              title='Качество и скорость'
            >
              <Icon d={SETTINGS} />
              {qualities.length > 0 && <span className={cl.qualityBadge}>{qualityLabel.replace('Авто · ', '')}</span>}
            </button>
          </div>

          <button
            type='button'
            className={cl.button}
            onClick={toggleFullscreen}
            title={fullscreen ? 'Выйти из полноэкранного режима (F)' : 'На весь экран (F)'}
          >
            <Icon d={fullscreen ? EXIT_FULL : FULL} />
          </button>
        </div>
      </div>

      {menu && (
        <div className={cl.menu} role='menu'>
          {qualities.length > 0 && (
            <>
              <div className={cl.menuTitle}>Качество</div>
              <button
                type='button'
                role='menuitemradio'
                aria-checked={level === -1}
                className={`${cl.menuItem} ${level === -1 ? cl.menuItemActive : ''}`}
                onClick={() => pickLevel(-1)}
              >
                Авто{level === -1 && autoLabel ? ` · ${autoLabel}p` : ''}
              </button>
              {qualities.map((q) => (
                <button
                  key={q.level}
                  type='button'
                  role='menuitemradio'
                  aria-checked={level === q.level}
                  className={`${cl.menuItem} ${level === q.level ? cl.menuItemActive : ''}`}
                  onClick={() => pickLevel(q.level)}
                >
                  {q.height}p{q.height >= 1080 ? <span className={cl.hd}>HD</span> : null}
                </button>
              ))}
            </>
          )}
          <div className={cl.menuTitle}>Скорость</div>
          <div className={cl.speeds}>
            {SPEEDS.map((s) => (
              <button
                key={s}
                type='button'
                className={`${cl.speed} ${speed === s ? cl.menuItemActive : ''}`}
                onClick={() => setSpeed(s)}
              >
                {s === 1 ? '1×' : `${s}×`}
              </button>
            ))}
          </div>
          {qualities.length === 0 && started && (
            <p className={cl.menuNote}>Качество можно будет выбрать, когда видео обработается</p>
          )}
        </div>
      )}
    </div>
  )
}
