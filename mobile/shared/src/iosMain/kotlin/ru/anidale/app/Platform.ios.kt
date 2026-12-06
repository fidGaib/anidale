package ru.anidale.app

import androidx.compose.foundation.layout.Box
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.window.ComposeUIViewController
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.svg.SvgDecoder
import com.apollographql.apollo.network.http.DefaultHttpEngine
import com.apollographql.apollo.network.http.HttpEngine
import platform.UIKit.UIViewController

// NSURLSession хранит cookie сессии сам (NSHTTPCookieStorage)
actual fun platformHttpEngine(): HttpEngine = DefaultHttpEngine()

// Загрузка картинок по сети на iOS (coil-network-ktor) подключится вместе с проектом Xcode
actual fun platformImageLoader(context: PlatformContext): ImageLoader =
    ImageLoader.Builder(context).components { add(SvgDecoder.Factory()) }.build()

// Сокет на iOS (NSURLSessionWebSocketTask) — вместе с проектом Xcode; пока новые сообщения видны после обновления
actual class PlatformSocket actual constructor(url: String, onOpen: () -> Unit, onText: (String) -> Unit) {
    actual fun start() = Unit
    actual fun stop() = Unit
    actual fun send(text: String) = Unit
}

// Плеер на iOS (AVPlayer) — вместе с проектом Xcode
@Composable
actual fun VideoPlayer(url: String, modifier: Modifier, audioOnly: Boolean) {
    Box(modifier, contentAlignment = Alignment.Center) { Text("Видео пока недоступно на iOS", color = Color.White) }
}

// Выбор фото на iOS (PHPickerViewController) — вместе с проектом Xcode
@Composable
actual fun rememberMediaPicker(onPicked: (List<PickedMedia>) -> Unit): () -> Unit = {}

// Скачивание на iOS — через общий доступ (UIActivityViewController), вместе с проектом Xcode
actual fun downloadFile(url: String, name: String): Boolean = false

// Запись голосовых на iOS (AVAudioRecorder) — вместе с проектом Xcode
@Composable
actual fun rememberVoiceRecorder(): VoiceRecorder = object : VoiceRecorder {
    override fun start(onStarted: (Boolean) -> Unit) = onStarted(false)
    override fun stop(): PickedMedia? = null
    override fun cancel() = Unit
}

/** Экран приложения для iOS: подключается из Swift (iosApp) — когда будет Mac. */
fun MainViewController(): UIViewController = ComposeUIViewController { App() }

// Плеер серий на iOS (AVPlayer с HLS) — вместе с проектом Xcode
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
    Box(modifier, contentAlignment = Alignment.Center) { Text("Видео пока недоступно на iOS", color = Color.White) }
}

// Музыка в фоне на iOS (AVPlayer + MPNowPlayingInfoCenter) — вместе с проектом Xcode
actual object MusicPlayer {
    private val _state = kotlinx.coroutines.flow.MutableStateFlow(PlayerState())
    actual val state: kotlinx.coroutines.flow.StateFlow<PlayerState> = _state
    actual fun play(queue: List<Track>, index: Int) = Unit
    actual fun toggle() = Unit
    actual fun next() = Unit
    actual fun previous() = Unit
    actual fun seek(ms: Long) = Unit
    actual fun setShuffle(on: Boolean) = Unit
    actual fun setRepeat(mode: Int) = Unit
    actual fun stop() = Unit
}

actual fun prefGet(key: String): String? = platform.Foundation.NSUserDefaults.standardUserDefaults.stringForKey(key)

actual fun prefSet(key: String, value: String?) {
    val d = platform.Foundation.NSUserDefaults.standardUserDefaults
    if (value == null) d.removeObjectForKey(key) else d.setObject(value, key)
}

@Composable
actual fun rememberFilePicker(mime: String, onPicked: (List<PickedMedia>) -> Unit): () -> Unit = {}

// Уведомления на iOS (UNUserNotificationCenter, APNs) — вместе с проектом Xcode
actual fun showSystemNotification(id: Int, title: String, text: String, data: Map<String, String>) = Unit

actual fun appInForeground(): Boolean = true

@Composable
actual fun RequestNotificationPermission() = Unit

// Push на iOS (APNs через Firebase) — вместе с проектом Xcode
actual suspend fun pushToken(): String? = null

actual fun pushPlatform(): String = "ios"

// Загрузка серий на iOS — вместе с проектом Xcode
actual suspend fun uploadAnimeVideo(file: PickedMedia, onProgress: (Int) -> Unit): Result<String> =
    Result.failure(IllegalStateException("Загрузка серий пока доступна только на Android"))

actual suspend fun deleteUploadedAnimeVideo(path: String) = Unit

@Composable
actual fun SystemBarsTheme(dark: Boolean) = Unit

// Выбор фото на iOS пока не подключён — редакторам аватара и историй открывать нечего
actual suspend fun loadPickedImage(media: PickedMedia, maxSide: Int): androidx.compose.ui.graphics.ImageBitmap? = null

actual fun encodeJpeg(image: androidx.compose.ui.graphics.ImageBitmap, quality: Int): ByteArray? = null
