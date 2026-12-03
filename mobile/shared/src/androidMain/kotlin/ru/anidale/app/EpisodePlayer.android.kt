package ru.anidale.app

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.ui.PlayerView
import kotlinx.coroutines.delay

/** Есть ли аппаратный или системный декодер: HEVC 10 бит — для hevc.m3u8, AV1 — для av1.m3u8. */
private fun hasDecoder(mime: String, profile: Int? = null): Boolean = runCatching {
    MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.any { info ->
        !info.isEncoder && info.supportedTypes.any { it.equals(mime, true) } &&
            (profile == null || info.getCapabilitiesForType(mime).profileLevels.any { it.profile == profile })
    }
}.getOrDefault(false)

/** Как на сайте: HEVC-копия без перекодирования, если телефон умеет; иначе AV1; иначе обычный mp4 (H.264). */
private fun episodeSources(hls: String, video: String): List<String> = buildList {
    if (hls.isNotBlank()) {
        if (hasDecoder("video/hevc", MediaCodecInfo.CodecProfileLevel.HEVCProfileMain10)) add(storageUrl("$hls/hevc.m3u8"))
        if (hasDecoder("video/av01")) add(storageUrl("$hls/av1.m3u8"))
    }
    if (video.isNotBlank()) add(storageUrl(video))
}

private tailrec fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}

@OptIn(UnstableApi::class)
@Composable
actual fun EpisodePlayer(
    hls: String,
    video: String,
    startAt: Double,
    marks: List<Pair<Double, Double>>,
    modifier: Modifier,
    control: PlayerControl?,
    onProgress: (position: Double, duration: Double, ended: Boolean) -> Unit,
) {
    val context = LocalContext.current
    val report by rememberUpdatedState(onProgress)
    val ctrl by rememberUpdatedState(control)
    // Пока выполняем команду комнаты, свои «действия» плеера наружу не отправляем
    val applying = remember { java.util.concurrent.atomic.AtomicBoolean(false) }
    val sources = remember(hls, video) { episodeSources(hls, video) }
    val player = remember(hls, video) {
        ExoPlayer.Builder(context)
            .setMediaSourceFactory(DefaultMediaSourceFactory(OkHttpDataSource.Factory(sharedOkHttp)))
            .setSeekBackIncrementMs(10_000)
            .setSeekForwardIncrementMs(10_000)
            .build()
    }
    DisposableEffect(player) {
        var current = 0
        fun play(i: Int, at: Long) {
            current = i
            sources.getOrNull(i)?.let { player.setMediaItem(MediaItem.fromUri(it), at) }
            player.prepare()
            player.playWhenReady = true
        }
        val listener = object : Player.Listener {
            // Не потянул вариант (нет декодера, битый плейлист) — пробуем следующий с того же места
            override fun onPlayerError(error: PlaybackException) {
                if (current + 1 < sources.size) play(current + 1, player.currentPosition)
            }

            override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                if (reason == Player.PLAY_WHEN_READY_CHANGE_REASON_USER_REQUEST && !applying.get()) ctrl?.userAction()
            }

            override fun onPositionDiscontinuity(oldPosition: Player.PositionInfo, newPosition: Player.PositionInfo, reason: Int) {
                if (reason == Player.DISCONTINUITY_REASON_SEEK && !applying.get()) ctrl?.userAction()
            }

            override fun onPlaybackStateChanged(state: Int) {
                if (state == Player.STATE_ENDED) report(player.duration / 1000.0, player.duration / 1000.0, true)
            }
        }
        player.addListener(listener)
        play(0, (startAt * 1000).toLong())
        onDispose {
            if (player.currentPosition > 0) report(player.currentPosition / 1000.0, player.duration.coerceAtLeast(0) / 1000.0, false)
            player.removeListener(listener)
            player.release()
        }
    }
    // Позиция для кнопки «Пропустить» и сохранения прогресса
    var position by remember(player) { mutableDoubleStateOf(0.0) }
    // Команды комнаты совместного просмотра
    LaunchedEffect(player, control) {
        control?.commands?.collect { c ->
            applying.set(true)
            when (c) {
                is PlayerControl.Command.Seek -> player.seekTo((c.seconds * 1000).toLong())
                is PlayerControl.Command.Play -> player.playWhenReady = c.playing
            }
            delay(400)
            applying.set(false)
        }
    }
    LaunchedEffect(player) {
        while (true) {
            delay(500)
            position = player.currentPosition / 1000.0
            ctrl?.let { it.position = position; it.playing = player.playWhenReady }
            if (player.isPlaying && player.duration > 0) report(position, player.duration / 1000.0, false)
        }
    }
    // Полный экран: поворот и скрытые системные панели; при уходе со страницы — как было
    val activity = remember(context) { context.activity() }
    DisposableEffect(activity) {
        onDispose {
            activity?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
            activity?.window?.let { WindowCompat.getInsetsController(it, it.decorView).show(WindowInsetsCompat.Type.systemBars()) }
        }
    }
    Box(modifier) {
        AndroidView(
            factory = { ctx ->
                PlayerView(ctx).apply {
                    this.player = player
                    useController = true
                    setShowNextButton(false)
                    setShowPreviousButton(false)
                    setFullscreenButtonClickListener { full ->
                        val a = activity ?: return@setFullscreenButtonClickListener
                        a.requestedOrientation = if (full) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
                        val c = WindowCompat.getInsetsController(a.window, a.window.decorView)
                        c.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                        if (full) c.hide(WindowInsetsCompat.Type.systemBars()) else c.show(WindowInsetsCompat.Type.systemBars())
                    }
                }
            },
            modifier = Modifier.matchParentSize(),
        )
        val skip = marks.firstOrNull { (from, to) -> to > from && position >= from && position < to - 1 }
        if (skip != null) {
            Button(
                onClick = { player.seekTo((skip.second * 1000).toLong()) },
                colors = ButtonDefaults.buttonColors(containerColor = Color.Black.copy(alpha = 0.7f), contentColor = Color.White),
                modifier = Modifier.align(Alignment.BottomEnd).padding(end = 12.dp, bottom = 56.dp),
            ) { Text(if (skip == marks.firstOrNull()) "Пропустить опенинг" else "Пропустить эндинг") }
        }
    }
}
