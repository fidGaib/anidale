import { ChangeEvent, RefObject } from 'react'

import { Seekable, usePayerStore } from '@/pages/watch/module'
import { formatMediaTime } from '@/shared/lib/time'

import cl from './ui.module.css'

/** Озвучка, субтитры или качество из плейлиста HLS. */
export interface TrackOption {
  id: number
  name: string
}

interface ControlsProps {
  ref__player: RefObject<Seekable>
  handle_screenfull: () => void
  handle_pip: () => void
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
}

const SKIP_SECONDS = 10
const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

export const ControlsVideo = ({
  ref__player,
  handle_screenfull,
  handle_pip,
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
}: ControlsProps) => {
  const handle__volume = usePayerStore((store) => store.handle__volume)
  const handle__play = usePayerStore((store) => store.handle__play)
  const handle_prodress_track = usePayerStore((store) => store.handle_prodress_track)
  const toggleMute = usePayerStore((store) => store.toggleMute)
  const handle__rate = usePayerStore((store) => store.handle__rate)
  const loadedSeconds = usePayerStore((store) => store.loadedSeconds)
  const playedSeconds = usePayerStore((store) => store.playedSeconds)
  const duration = usePayerStore((store) => store.duration)
  const playing = usePayerStore((store) => store.playing)
  const volume = usePayerStore((store) => store.volume)
  const muted = usePayerStore((store) => store.muted)
  const playbackRate = usePayerStore((store) => store.playbackRate)

  // Длительность приходит от плеера; до неё перемотка ограничена загруженным фрагментом
  const total = duration || loadedSeconds
  const skip = (delta: number) => {
    const target = Math.min(Math.max(playedSeconds + delta, 0), total)
    handle_prodress_track(target, ref__player)
  }

  return (
    <>
      <div className={cl.video__controls_play} onClick={handle__play}>
        {playing ? <img src='/icons/pause.svg' alt='' /> : <img src='/icons/play.svg' alt='' />}
      </div>
      <div className={cl.video__controls}>
        <button type='button' className={cl.video__controls_skip} onClick={() => skip(-SKIP_SECONDS)}>
          −{SKIP_SECONDS} с
        </button>
        <input
          type='range'
          onChange={(e: ChangeEvent<HTMLInputElement>) => handle_prodress_track(e.target.value, ref__player)}
          min={0}
          max={total}
          value={Math.min(playedSeconds, total)}
          step={1}
          aria-label='Позиция в серии'
          className={cl.video__controls_track}
        />
        <span className={cl.video__controls_time}>
          {formatMediaTime(playedSeconds)} / {formatMediaTime(duration)}
        </span>
        <button type='button' className={cl.video__controls_skip} onClick={() => skip(SKIP_SECONDS)}>
          +{SKIP_SECONDS} с
        </button>
        <button
          type='button'
          className={cl.video__controls_icon}
          onClick={toggleMute}
          aria-label={muted ? 'Включить звук' : 'Выключить звук'}
          title={muted ? 'Включить звук (M)' : 'Выключить звук (M)'}
        >
          <img className={muted ? cl.video__controls_muted : ''} src='/icons/mute.svg' alt='' />
        </button>
        <input
          type='range'
          onChange={handle__volume}
          min={0}
          max={1}
          value={muted ? 0 : volume}
          step={0.1}
          aria-label='Громкость'
          className={cl.video__controls_volume}
        />
        <select
          className={cl.video__controls_rate}
          aria-label='Скорость воспроизведения'
          value={playbackRate}
          onChange={(e) => handle__rate(Number(e.target.value))}
        >
          {RATES.map((rate) => (
            <option value={rate} key={rate}>
              {rate}×
            </option>
          ))}
        </select>
        {qualities.length > 1 && (
          <select
            className={cl.video__controls_track_select}
            aria-label='Качество'
            title='Качество'
            value={quality}
            onChange={(e) => onQuality?.(Number(e.target.value))}
          >
            <option value={-1}>⚙ Авто{autoQualityName ? ` (${autoQualityName})` : ''}</option>
            {qualities.map((q) => (
              <option value={q.id} key={q.id}>
                ⚙ {q.name}
              </option>
            ))}
          </select>
        )}
        {audioTracks.length > 1 && (
          <select
            className={cl.video__controls_track_select}
            aria-label='Озвучка'
            title='Озвучка'
            value={audioTrack}
            onChange={(e) => onAudio?.(Number(e.target.value))}
          >
            {audioTracks.map((track) => (
              <option value={track.id} key={track.id}>
                🔊 {track.name}
              </option>
            ))}
          </select>
        )}
        {subtitleTracks.length > 0 && (
          <select
            className={cl.video__controls_track_select}
            aria-label='Субтитры'
            title='Субтитры'
            value={subtitleTrack}
            onChange={(e) => onSubtitle?.(Number(e.target.value))}
          >
            <option value={-1}>CC выкл.</option>
            {subtitleTracks.map((track) => (
              <option value={track.id} key={track.id}>
                CC {track.name}
              </option>
            ))}
          </select>
        )}
        <button
          type='button'
          className={cl.video__controls_icon}
          onClick={handle_pip}
          aria-label='Картинка в картинке'
          title='Картинка в картинке'
        >
          <span className={cl.video__controls_pip}>PiP</span>
        </button>
        <img
          width={'30px'}
          style={{ marginLeft: '10px', cursor: 'pointer' }}
          onClick={handle_screenfull}
          src='/icons/fullscreen.svg'
          alt='На весь экран'
        />
      </div>
    </>
  )
}
