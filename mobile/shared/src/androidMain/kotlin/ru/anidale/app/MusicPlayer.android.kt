package ru.anidale.app

import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.net.Uri
import androidx.annotation.OptIn
import androidx.core.content.ContextCompat
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.MediaController
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import androidx.media3.session.SessionToken
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Служба фонового воспроизведения: держит ExoPlayer и MediaSession. Media3 сам показывает
 * уведомление с кнопками, управление на экране блокировки и реагирует на наушники.
 */
@OptIn(UnstableApi::class)
class PlaybackService : MediaSessionService() {
    private var session: MediaSession? = null

    override fun onCreate() {
        super.onCreate()
        // Служба может подняться раньше экрана (после перезапуска процесса) — контекст нужен cookie
        initPlatform(applicationContext)
        val player = ExoPlayer.Builder(this)
            .setMediaSourceFactory(DefaultMediaSourceFactory(OkHttpDataSource.Factory(sharedOkHttp)))
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .build()
        val launch = packageManager.getLaunchIntentForPackage(packageName)
        val builder = MediaSession.Builder(this, player)
        if (launch != null) {
            builder.setSessionActivity(PendingIntent.getActivity(this, 0, launch, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        }
        session = builder.build()
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? = session

    // Приложение смахнули из недавних: если ничего не играет — закрываемся
    override fun onTaskRemoved(rootIntent: android.content.Intent?) {
        val p = session?.player
        if (p == null || !p.playWhenReady || p.mediaItemCount == 0) stopSelf()
    }

    override fun onDestroy() {
        session?.run {
            player.release()
            release()
        }
        session = null
        super.onDestroy()
    }
}

actual object MusicPlayer {
    private val _state = MutableStateFlow(PlayerState())
    actual val state: StateFlow<PlayerState> = _state.asStateFlow()
    private var controller: MediaController? = null
    private var connecting = false
    private val waiting = mutableListOf<(MediaController) -> Unit>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var ticker: Job? = null

    /** Подключаемся к службе при первой команде; команды до подключения ждут в очереди. */
    private fun withController(f: (MediaController) -> Unit) {
        controller?.let { return f(it) }
        waiting += f
        if (connecting) return
        connecting = true
        val ctx: Context = appContext()
        val token = SessionToken(ctx, ComponentName(ctx, PlaybackService::class.java))
        val future = MediaController.Builder(ctx, token).buildAsync()
        future.addListener({
            connecting = false
            val c = runCatching { future.get() }.getOrNull() ?: return@addListener waiting.clear()
            controller = c
            c.addListener(listener)
            waiting.toList().forEach { it(c) }
            waiting.clear()
        }, ContextCompat.getMainExecutor(ctx))
    }

    private val listener = object : Player.Listener {
        override fun onEvents(player: Player, events: Player.Events) = sync(player)
    }

    private fun sync(p: Player) {
        _state.update {
            it.copy(
                index = if (p.mediaItemCount == 0) -1 else p.currentMediaItemIndex,
                playing = p.isPlaying,
                buffering = p.playbackState == Player.STATE_BUFFERING,
                position = p.currentPosition,
                duration = p.duration.takeIf { d -> d != C.TIME_UNSET } ?: 0,
                shuffle = p.shuffleModeEnabled,
                repeat = when (p.repeatMode) {
                    Player.REPEAT_MODE_ALL -> 1
                    Player.REPEAT_MODE_ONE -> 2
                    else -> 0
                },
            )
        }
        // Позицию обновляем, только пока играет
        if (p.isPlaying && ticker?.isActive != true) {
            ticker = scope.launch {
                while (isActive && p.isPlaying) {
                    _state.update { it.copy(position = p.currentPosition) }
                    delay(500)
                }
            }
        }
    }

    actual fun play(queue: List<Track>, index: Int) {
        _state.update { it.copy(queue = queue, index = index, position = 0, duration = 0) }
        withController { c ->
            val items = queue.mapIndexed { i, t ->
                MediaItem.Builder()
                    .setMediaId("$i:${t.file}")
                    .setUri(Uri.parse(storageUrl(t.file)))
                    .setMediaMetadata(
                        MediaMetadata.Builder()
                            .setTitle(t.title.ifBlank { "Без названия" })
                            .setArtist(t.artist.ifBlank { null })
                            .setArtworkUri(Uri.parse("$SITE_URL/favicon-light.png"))
                            .build(),
                    )
                    .build()
            }
            c.setMediaItems(items, index, 0)
            c.prepare()
            c.play()
        }
    }

    actual fun toggle() = withController { if (it.isPlaying) it.pause() else it.play() }
    actual fun next() = withController { if (it.hasNextMediaItem()) it.seekToNextMediaItem() }
    actual fun previous() = withController { it.seekToPrevious() }
    actual fun seek(ms: Long) = withController {
        it.seekTo(ms)
        _state.update { s -> s.copy(position = ms) }
    }
    actual fun setShuffle(on: Boolean) = withController { it.shuffleModeEnabled = on }
    actual fun setRepeat(mode: Int) = withController {
        it.repeatMode = when (mode) {
            1 -> Player.REPEAT_MODE_ALL
            2 -> Player.REPEAT_MODE_ONE
            else -> Player.REPEAT_MODE_OFF
        }
    }
    actual fun stop() {
        controller?.run {
            stop()
            clearMediaItems()
        }
        _state.value = PlayerState()
    }
}

private val prefs by lazy { appContext().getSharedPreferences("anidale", Context.MODE_PRIVATE) }

actual fun prefGet(key: String): String? = prefs.getString(key, null)

actual fun prefSet(key: String, value: String?) {
    prefs.edit().apply { if (value == null) remove(key) else putString(key, value) }.apply()
}
