package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import coil3.compose.AsyncImage

/**
 * Видео на весь экран или в блоке: родной плеер платформы (на Android — ExoPlayer через тот же
 * HTTP-клиент, что и API, — вложениям сообщений нужна cookie сессии). Перемотка — запросами Range.
 */
@Composable
expect fun VideoPlayer(url: String, modifier: Modifier = Modifier, audioOnly: Boolean = false)

/** Окно на весь экран поверх приложения; «назад» закрывает его. */
@Composable
private fun FullScreen(onClose: () -> Unit, content: @Composable BoxScope.() -> Unit) {
    Dialog(
        onDismissRequest = onClose,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            content()
            IconButton(onClick = onClose, modifier = Modifier.safeDrawingPadding().padding(8.dp).align(Alignment.TopStart)) {
                Text("✕", color = Color.White, fontSize = 22.sp)
            }
        }
    }
}

/** Фото альбома на весь экран: листание вбок, щипок и двойной тап — увеличение. */
@Composable
fun PhotoViewer(urls: List<String>, start: Int, onClose: () -> Unit) {
    FullScreen(onClose) {
        val pager = rememberPagerState(initialPage = start) { urls.size }
        HorizontalPager(pager, Modifier.fillMaxSize(), beyondViewportPageCount = 1) { page ->
            ZoomableImage(urls[page])
        }
        if (urls.size > 1) {
            Text(
                "${pager.currentPage + 1} / ${urls.size}",
                color = Color.White,
                fontSize = 15.sp,
                modifier = Modifier.align(Alignment.TopCenter).safeDrawingPadding().padding(top = 18.dp),
            )
        }
    }
}

@Composable
private fun ZoomableImage(url: String) {
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(Offset.Zero) }
    Box(
        Modifier.fillMaxSize()
            .pointerInput(url) {
                detectTapGestures(onDoubleTap = {
                    if (scale > 1f) { scale = 1f; offset = Offset.Zero } else scale = 2.5f
                })
            }
            .pointerInput(url) {
                // Щипок (два пальца) — масштаб; сдвиг одним пальцем — только у увеличенной картинки.
                // Иначе движение не трогаем: его забирает листание фото вбок
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    do {
                        val event = awaitPointerEvent()
                        if (event.changes.size > 1 || scale > 1f) {
                            scale = (scale * event.calculateZoom()).coerceIn(1f, 5f)
                            offset = if (scale == 1f) Offset.Zero else offset + event.calculatePan()
                            event.changes.forEach { if (it.positionChanged()) it.consume() }
                        }
                    } while (event.changes.any { it.pressed })
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        AsyncImage(
            model = url,
            contentDescription = null,
            contentScale = ContentScale.Fit,
            modifier = Modifier.fillMaxSize().graphicsLayer {
                scaleX = scale
                scaleY = scale
                translationX = offset.x
                translationY = offset.y
            },
        )
    }
}

/** Видео на весь экран, сразу играет. */
@Composable
fun VideoViewer(url: String, onClose: () -> Unit) {
    FullScreen(onClose) {
        VideoPlayer(url, Modifier.fillMaxSize().safeDrawingPadding())
    }
}

/** Аудио из сообщения: панель снизу с плеером (кнопки и перемотка видны всегда). */
@Composable
fun AudioViewer(name: String, url: String, onClose: () -> Unit) {
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures { onClose() } }, contentAlignment = Alignment.BottomCenter) {
            androidx.compose.material3.Surface(
                shape = androidx.compose.foundation.shape.RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
                color = Color(0xFF1E1A19),
                modifier = Modifier.fillMaxWidth().pointerInput(Unit) { detectTapGestures { } },
            ) {
                androidx.compose.foundation.layout.Column(Modifier.navigationBarsPadding().padding(16.dp)) {
                    Text("♪ $name", color = Color.White, fontSize = 15.sp, maxLines = 1)
                    VideoPlayer(url, Modifier.fillMaxWidth().height(150.dp), audioOnly = true)
                }
            }
        }
    }
}
