import { useCallback, useEffect, useRef, useState } from 'react'
import type ReactPlayerType from 'react-player'
import ReactPlayerLazy from 'react-player/lazy'
import screenfull from 'screenfull'

import { useDarkModeStore } from '@/shared/lib/theme'
import { qualityHeight } from '@/shared/lib/video-source'

import { ControlsVideo, type MarkRange, type TrackOption } from './controls'
import { usePlayerStore } from './module'
import cl from './ui.module.css'

/**
 * Vite 8 отдаёт CommonJS-модуль react-player/lazy как { default: Component }.
 * Без разворота React получает объект вместо компонента и падает с ошибкой #130.
 */
const ReactPlayer = (ReactPlayerLazy as unknown as { default?: typeof ReactPlayerLazy }).default ?? ReactPlayerLazy

const SKIP_SECONDS = 10
/** Сколько секунд ждать перед следующей серией, когда эта закончилась. */
const NEXT_COUNTDOWN = 8

const isHls = (src: string) => /\.m3u8($|\?)/.test(src)

/**
 * hls.js из бандла, а не с CDN: react-player берёт window.Hls, если он уже есть.
 * Грузится отдельным чанком и только для серий в HLS. false — браузер не умеет MSE (старый iOS):
 * тогда плейлист играет сам браузер.
 */
let hlsReady: Promise<boolean> | null = null
const loadHls = () =>
  (hlsReady ??= import('hls.js')
    .then(({ default: Hls }) => {
      Object.assign(window, { Hls })
      return Hls.isSupported()
    })
    .catch(() => false))

/** То немногое из hls.js, что нужно для дорожек и качества. */
interface HlsTracks {
  levels: { height: number; width: number }[]
  /** Текущее качество; запись переключает сразу, -1 — автоматически */
  currentLevel: number
  /** С какого качества начать; -1 — по оценке скорости сети */
  startLevel: number
  autoLevelEnabled: boolean
  audioTracks: { name: string; lang?: string; default?: boolean }[]
  audioTrack: number
  subtitleTracks: { name: string; lang?: string; default?: boolean }[]
  subtitleTrack: number
  subtitleDisplay: boolean
  on: (event: string, fn: () => void) => void
  off: (event: string, fn: () => void) => void
}

const AUDIO_KEY = 'anidale:player:audio'
const SUBTITLE_KEY = 'anidale:player:subtitles'
const QUALITY_KEY = 'anidale:player:quality'

/** Короткая сторона кадра — так качество называют все: 1080p, 480p. */
const levelHeight = (level: { height: number; width: number }) => qualityHeight(Math.min(level.height, level.width))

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

/** Отметки серии в секундах; конец не больше начала — отметки нет. */
export interface EpisodeMarks {
  openingStart: number
  openingEnd: number
  endingStart: number
  endingEnd: number
}

interface Props {
  title: string
  /** Адрес видеофайла; пустая строка — видео ещё не загружено. */
  src: string
  description?: string
  /** Серия закончилась: сохранить прогресс. */
  onEnded?: () => void
  /** Открыть следующую серию; без него после конца серии ничего не происходит. */
  onNext?: () => void
  /** Место, с которого продолжить серию (секунды). */
  startAt?: number
  /** Плеер продвинулся: страница сохраняет прогресс. */
  onProgressSave?: (playedSeconds: number, duration: number) => void
  marks?: EpisodeMarks
  /** Совместный просмотр: следующую серию выбирает комната, отсчёт не нужен. */
  autoNext?: boolean
}

export const VideoPlayer = ({
  title,
  src,
  description,
  onEnded,
  onNext,
  startAt = 0,
  onProgressSave,
  marks,
  autoNext = true,
}: Props) => {
  const playerRef = useRef<ReactPlayerType>(null)
  const fullscreenRef = useRef<HTMLDivElement>(null)
  // Стартовая позиция может прийти позже монтирования (запрос прогресса), поэтому храним её в ref
  const startAtRef = useRef(Math.max(startAt, 0))
  startAtRef.current = Math.max(startAt, 0)
  // store player
  const playing = usePlayerStore((store) => store.playing)
  const volume = usePlayerStore((store) => store.volume)
  const muted = usePlayerStore((store) => store.muted)
  const playbackRate = usePlayerStore((store) => store.playbackRate)
  const buffering = usePlayerStore((store) => store.buffering)
  const playedSeconds = usePlayerStore((store) => store.playedSeconds)
  const loadedSeconds = usePlayerStore((store) => store.loadedSeconds)
  const duration = usePlayerStore((store) => store.duration)
  const togglePlay = usePlayerStore((store) => store.togglePlay)
  const setPlaying = usePlayerStore((store) => store.setPlaying)
  const setProgress = usePlayerStore((store) => store.setProgress)
  const setDuration = usePlayerStore((store) => store.setDuration)
  const seekPlayer = usePlayerStore((store) => store.seekPlayer)
  const toggleMute = usePlayerStore((store) => store.toggleMute)
  const changeVolume = usePlayerStore((store) => store.changeVolume)
  const setBuffering = usePlayerStore((store) => store.setBuffering)
  const resetProgress = usePlayerStore((store) => store.resetProgress)
  const registerSeek = usePlayerStore((store) => store.registerSeek)
  const toggleFullscreen = useCallback(() => {
    if (fullscreenRef.current) screenfull.toggle(fullscreenRef.current)
  }, [])
  const [fullscreen, setFullscreen] = useState(false)
  useEffect(() => {
    if (!screenfull.isEnabled) return
    const onChange = () => setFullscreen(screenfull.element === fullscreenRef.current)
    screenfull.on('change', onChange)
    return () => screenfull.off('change', onChange)
  }, [])

  // Панель прячется через 2,5 с без движения мыши, пока серия играет и меню закрыто
  const [awake, setAwake] = useState(true)
  const [menuOpen, setMenuOpen] = useState(false)
  const hideTimer = useRef<number | undefined>(undefined)
  const wake = useCallback(() => {
    setAwake(true)
    window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => setAwake(false), 2500)
  }, [])
  useEffect(() => () => window.clearTimeout(hideTimer.current), [])
  // Картинка в картинке: HTML5-видео умеет это само, остальные источники просто игнорируем
  const togglePip = useCallback(async () => {
    const player = playerRef.current as unknown as { getInternalPlayer?: () => HTMLVideoElement | null }
    const video = player?.getInternalPlayer?.()
    if (!video) return
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture()
      else await video.requestPictureInPicture()
    } catch {
      // Браузер не поддерживает PiP или запрос отменён — ничего не ломаем
    }
  }, [])

  // Перемотка без ссылки на плеер: совместный просмотр и кнопки пропуска
  useEffect(() => {
    registerSeek((seconds) => playerRef.current?.seekTo(seconds, 'seconds'))
    return () => registerSeek(null)
  }, [registerSeek])

  // Новая серия начинается с нуля, а не с позиции предыдущей
  useEffect(() => {
    resetProgress()
  }, [src, resetProgress])

  // Продолжение просмотра: ставим сохранённую позицию, когда известна длительность.
  // onReady срабатывает до метаданных, и seekTo на этом этапе теряется.
  const resumed = useRef(false)
  const tryResume = useCallback((knownDuration: number) => {
    const target = startAtRef.current
    if (resumed.current || target <= 1 || knownDuration <= 0) return
    resumed.current = true
    playerRef.current?.seekTo(Math.min(target, knownDuration))
  }, [])

  const handleDuration = useCallback(
    (value: number) => {
      setDuration(value)
      tryResume(value)
    },
    [setDuration, tryResume],
  )

  // Прогресс мог загрузиться после метаданных — тогда досылаем перемотку отдельно
  useEffect(() => {
    tryResume(usePlayerStore.getState().duration)
  }, [startAt, tryResume])

  const handleProgress = useCallback(
    (state: { playedSeconds: number; loadedSeconds: number }) => {
      setProgress(state)
      onProgressSave?.(state.playedSeconds, duration)
    },
    [duration, setProgress, onProgressSave],
  )

  // Клавиши как в привычных плеерах; поля ввода не перехватываем
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null
      if (target?.closest('input, textarea, select, [contenteditable="true"]')) return
      const total = duration || loadedSeconds
      const seek = (seconds: number) => seekPlayer(Math.min(Math.max(seconds, 0), total), playerRef)
      if (event.code === 'Space') {
        event.preventDefault()
        togglePlay()
      } else if (event.code === 'ArrowLeft') {
        event.preventDefault()
        seek(playedSeconds - SKIP_SECONDS)
      } else if (event.code === 'ArrowRight') {
        event.preventDefault()
        seek(playedSeconds + SKIP_SECONDS)
      } else if (event.key.toLowerCase() === 'f') {
        toggleFullscreen()
      } else if (event.key.toLowerCase() === 'm') {
        toggleMute()
      } else if (event.code === 'ArrowUp') {
        event.preventDefault()
        changeVolume(0.1)
      } else if (event.code === 'ArrowDown') {
        event.preventDefault()
        changeVolume(-0.1)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [changeVolume, duration, togglePlay, seekPlayer, toggleFullscreen, loadedSeconds, playedSeconds, toggleMute])

  const theme = useDarkModeStore((store) => store.theme)

  // Для HLS ждём hls.js, иначе react-player пойдёт за ним на CDN
  const hls = isHls(src)
  const [hlsSupported, setHlsSupported] = useState<boolean | null>(null)
  useEffect(() => {
    if (!hls) return
    let alive = true
    void loadHls().then((ok) => alive && setHlsSupported(ok))
    return () => {
      alive = false
    }
  }, [hls])
  const playerReady = !hls || hlsSupported !== null

  // ---------- Озвучки и субтитры (только HLS) ----------
  const [audioTracks, setAudioTracks] = useState<TrackOption[]>([])
  const [audioTrack, setAudioTrack] = useState(-1)
  const [subtitleTracks, setSubtitleTracks] = useState<TrackOption[]>([])
  const [subtitleTrack, setSubtitleTrack] = useState(-1)
  const [qualities, setQualities] = useState<TrackOption[]>([])
  /** Выбор зрителя: номер качества в hls.js или -1 — автоматически */
  const [quality, setQuality] = useState(-1)
  /** Что играет сейчас — для подписи «Авто (1080p)» */
  const [playingLevel, setPlayingLevel] = useState(-1)
  const hlsRef = useRef<HlsTracks | null>(null)

  const handleReady = useCallback(() => {
    const player = playerRef.current as unknown as { getInternalPlayer?: (key?: string) => unknown }
    const instance = player?.getInternalPlayer?.('hls') as HlsTracks | undefined
    if (!instance || hlsRef.current === instance) return
    hlsRef.current = instance
    const sync = () => {
      setAudioTracks(instance.audioTracks.map((t, id) => ({ id, name: t.name })))
      setAudioTrack(instance.audioTrack)
      setSubtitleTracks(instance.subtitleTracks.map((t, id) => ({ id, name: t.name })))
      setSubtitleTrack(instance.subtitleDisplay ? instance.subtitleTrack : -1)
      setQualities(
        instance.levels
          .map((level, id) => ({ id, name: `${levelHeight(level)}p` }))
          .sort((a, b) => parseInt(b.name) - parseInt(a.name)),
      )
      setQuality(instance.autoLevelEnabled ? -1 : instance.currentLevel)
      setPlayingLevel(instance.currentLevel)
    }
    // Качество запоминается высотой кадра. «Авто» начинает с лучшего: копия 1080p в плейлисте
    // помечена пиковым битрейтом длинных сегментов, и по оценке сети hls.js почти всегда начал бы с 480p
    const applyQuality = () => {
      const wanted = Number(readPref(QUALITY_KEY))
      const index = wanted ? instance.levels.findIndex((level) => levelHeight(level) === wanted) : -1
      if (index >= 0) {
        instance.currentLevel = index
      } else {
        const best = instance.levels.reduce(
          (top, level, i) => (top < 0 || levelHeight(level) > levelHeight(instance.levels[top]) ? i : top),
          -1,
        )
        if (best >= 0) instance.startLevel = best
      }
    }
    // Выбор зрителя запоминается по названию дорожки: «AniLibria», «Надписи»
    const applyPrefs = () => {
      const audio = readPref(AUDIO_KEY)
      const audioIndex = instance.audioTracks.findIndex((t) => t.name === audio)
      if (audioIndex >= 0 && audioIndex !== instance.audioTrack) instance.audioTrack = audioIndex
      const subs = readPref(SUBTITLE_KEY)
      if (subs === 'off') {
        instance.subtitleTrack = -1
      } else {
        const subIndex = instance.subtitleTracks.findIndex((t) => t.name === subs)
        const fallback = instance.subtitleTracks.findIndex((t) => t.default)
        const pick = subIndex >= 0 ? subIndex : fallback
        if (pick >= 0) {
          instance.subtitleDisplay = true
          instance.subtitleTrack = pick
        }
      }
      sync()
    }
    // Реплики по умолчанию у нижнего края — под панелью управления. Поднимаем их на несколько строк
    const video = player?.getInternalPlayer?.() as HTMLVideoElement | undefined
    if (video) {
      // Уже показанную реплику браузер не перерисует, поэтому правим все загруженные реплики сразу,
      // а cuechange ловит подгруженные позже
      const lift = (track: TextTrack) => {
        const apply = () => {
          for (const cue of Array.from(track.cues ?? [])) {
            const vtt = cue as VTTCue
            if (vtt.line === 'auto') {
              vtt.snapToLines = true
              vtt.line = -4
            }
          }
        }
        apply()
        track.addEventListener('cuechange', apply)
      }
      Array.from(video.textTracks).forEach(lift)
      video.textTracks.addEventListener('addtrack', (event) => event.track && lift(event.track))
    }
    instance.on('hlsManifestParsed', applyQuality)
    instance.on('hlsManifestParsed', applyPrefs)
    instance.on('hlsLevelSwitched', sync)
    instance.on('hlsAudioTracksUpdated', sync)
    instance.on('hlsAudioTrackSwitched', sync)
    instance.on('hlsSubtitleTracksUpdated', applyPrefs)
    instance.on('hlsSubtitleTrackSwitch', sync)
    if (instance.levels.length) applyQuality()
    if (instance.audioTracks.length || instance.subtitleTracks.length || instance.levels.length) applyPrefs()
  }, [])

  useEffect(() => {
    hlsRef.current = null
    setAudioTracks([])
    setSubtitleTracks([])
    setAudioTrack(-1)
    setSubtitleTrack(-1)
    setQualities([])
    setQuality(-1)
    setPlayingLevel(-1)
  }, [src])

  const chooseAudio = (id: number) => {
    const instance = hlsRef.current
    if (!instance) return
    instance.audioTrack = id
    writePref(AUDIO_KEY, instance.audioTracks[id]?.name ?? '')
    setAudioTrack(id)
  }
  const chooseSubtitle = (id: number) => {
    const instance = hlsRef.current
    if (!instance) return
    instance.subtitleDisplay = id >= 0
    instance.subtitleTrack = id
    writePref(SUBTITLE_KEY, id >= 0 ? instance.subtitleTracks[id]?.name ?? '' : 'off')
    setSubtitleTrack(id)
  }

  const chooseQuality = (id: number) => {
    const instance = hlsRef.current
    if (!instance) return
    instance.currentLevel = id
    const level = instance.levels[id]
    writePref(QUALITY_KEY, level ? String(levelHeight(level)) : 'auto')
    setQuality(id)
  }
  const autoQualityName = qualities.find((q) => q.id === playingLevel)?.name

  // ---------- Пропуск опенинга и эндинга ----------
  const hasOpening = Boolean(marks && marks.openingEnd > marks.openingStart)
  const hasEnding = Boolean(marks && marks.endingEnd > marks.endingStart)
  const inOpening = hasOpening && marks && playedSeconds >= marks.openingStart && playedSeconds < marks.openingEnd - 1
  const inEnding = hasEnding && marks && playedSeconds >= marks.endingStart && playedSeconds < marks.endingEnd - 1
  const skipTo = (seconds: number) => seekPlayer(seconds, playerRef)
  const markRanges: MarkRange[] = []
  if (hasOpening && marks) markRanges.push({ start: marks.openingStart, end: marks.openingEnd })
  if (hasEnding && marks) markRanges.push({ start: marks.endingStart, end: marks.endingEnd })
  const controlsVisible = awake || !playing || menuOpen

  // ---------- Следующая серия ----------
  const [countdown, setCountdown] = useState<number | null>(null)
  useEffect(() => setCountdown(null), [src])
  useEffect(() => {
    if (countdown === null) return
    if (countdown <= 0) {
      setCountdown(null)
      onNext?.()
      return
    }
    const timer = window.setTimeout(() => setCountdown((value) => (value === null ? null : value - 1)), 1000)
    return () => window.clearTimeout(timer)
  }, [countdown, onNext])

  const handleEnded = () => {
    onEnded?.()
    if (onNext && autoNext) setCountdown(NEXT_COUNTDOWN)
  }

  return (
    <>
      <p className={cl.title} style={{ color: `${theme === 'dark' ? 'lightgrey' : '#000'}` }}>
        {title}
      </p>
      <div
        className={`${cl.video__wrapper} ${controlsVisible ? '' : cl.idle}`}
        ref={fullscreenRef}
        onMouseMove={wake}
        onMouseLeave={() => setAwake(false)}
      >
        {src && playerReady ? (
          <>
            <ReactPlayer
              url={src}
              playing={playing}
              controls={false}
              width={'100%'}
              height={'100%'}
              volume={volume}
              muted={muted}
              playbackRate={playbackRate}
              playsinline
              config={{
                file: {
                  // Без MSE плейлист отдаём браузеру как есть (Safari на iOS играет HLS сам)
                  forceDisableHls: hls && !hlsSupported,
                  // Без ограничения по размеру плеера: качеств всего два (1080p и 480p), и в окне меньше 1080 строк
                  // hls.js иначе навсегда застрял бы на 480p
                  hlsOptions: { capLevelToPlayerSize: false, startLevel: -1, renderTextTracksNatively: true },
                  attributes: { crossOrigin: 'anonymous' },
                },
              }}
              progressInterval={500}
              onReady={handleReady}
              onProgress={handleProgress}
              onDuration={handleDuration}
              onEnded={handleEnded}
              onBuffer={() => setBuffering(true)}
              onBufferEnd={() => setBuffering(false)}
              onPlay={() => {
                setBuffering(false)
                if (!usePlayerStore.getState().playing) setPlaying(true)
              }}
              onPause={() => {
                if (usePlayerStore.getState().playing) setPlaying(false)
              }}
              // eslint-disable-next-line @typescript-eslint/ban-ts-comment
              // @ts-ignore
              ref={playerRef}
              className={cl.video}
            />
            {buffering && (
              <div className={cl.buffering} role='status' aria-label='Загрузка видео'>
                <span className={cl.spinner} />
              </div>
            )}
            {inOpening && marks && (
              <button type='button' className={cl.skip} onClick={() => skipTo(marks.openingEnd)}>
                Пропустить опенинг ›
              </button>
            )}
            {inEnding && marks && (
              <button type='button' className={cl.skip} onClick={() => (onNext ? onNext() : skipTo(marks.endingEnd))}>
                {onNext ? 'Следующая серия ›' : 'Пропустить эндинг ›'}
              </button>
            )}
            {countdown !== null && onNext && (
              <div className={cl.nextOverlay} role='dialog' aria-label='Следующая серия'>
                <span className={cl.nextCount}>Следующая серия через {countdown}</span>
                <div className={cl.nextActions}>
                  <button type='button' className={cl.nextNow} onClick={() => (setCountdown(null), onNext())}>
                    Смотреть сейчас
                  </button>
                  <button type='button' className={cl.nextCancel} onClick={() => setCountdown(null)}>
                    Отмена
                  </button>
                </div>
              </div>
            )}
            <ControlsVideo
              playerRef={playerRef}
              toggleFullscreen={toggleFullscreen}
              togglePip={togglePip}
              visible={controlsVisible}
              fullscreen={fullscreen}
              onMenu={setMenuOpen}
              marks={markRanges}
              audioTracks={audioTracks}
              audioTrack={audioTrack}
              onAudio={chooseAudio}
              subtitleTracks={subtitleTracks}
              subtitleTrack={subtitleTrack}
              onSubtitle={chooseSubtitle}
              qualities={qualities}
              quality={quality}
              autoQualityName={autoQualityName}
              onQuality={chooseQuality}
            />
          </>
        ) : src ? (
          <div className={cl.buffering} role='status' aria-label='Загрузка плеера'>
            <span className={cl.spinner} />
          </div>
        ) : (
          <div className={cl.empty}>
            <img src='/icons/video.svg' alt='' />
            <span>Видео этой серии ещё не загружено</span>
          </div>
        )}
      </div>
      {description && <p className={cl.description}>{description}</p>}
    </>
  )
}
