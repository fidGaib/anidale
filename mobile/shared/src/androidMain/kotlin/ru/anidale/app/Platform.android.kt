package ru.anidale.app

import android.content.Context
import android.content.SharedPreferences
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.crossfade
import coil3.svg.SvgDecoder
import com.apollographql.apollo.network.http.DefaultHttpEngine
import com.apollographql.apollo.network.http.HttpEngine
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.concurrent.TimeUnit

private lateinit var appContext: Context

internal fun appContext(): Context = appContext

/** Вызывается один раз из MainActivity: нужен контекст, чтобы сохранять cookie сессии. */
fun initPlatform(context: Context) {
    appContext = context.applicationContext
}

/**
 * Один HTTP-клиент на всё приложение: GraphQL, картинки и сокет делят соединения и cookie сессии.
 * Создаётся при первом обращении (не в главном потоке).
 */
internal val sharedOkHttp: OkHttpClient by lazy {
    OkHttpClient.Builder()
        .cookieJar(PersistentCookieJar(appContext))
        .pingInterval(25, TimeUnit.SECONDS)
        // Видео до 2 ГБ: сервер проверяет файл после загрузки, ответ может идти не сразу
        .readTimeout(3, TimeUnit.MINUTES)
        .writeTimeout(1, TimeUnit.MINUTES)
        .build()
}

actual fun platformHttpEngine(): HttpEngine = DefaultHttpEngine { sharedOkHttp }

actual fun platformImageLoader(context: PlatformContext): ImageLoader =
    ImageLoader.Builder(context)
        .components {
            add(OkHttpNetworkFetcherFactory(callFactory = { sharedOkHttp }))
            add(SvgDecoder.Factory())
        }
        .crossfade(true)
        .build()

/** WebSocket на OkHttp: при обрыве переподключается через 1, 2, 4… секунды (не дольше 15). */
actual class PlatformSocket actual constructor(
    private val url: String,
    private val onOpen: () -> Unit,
    private val onText: (String) -> Unit,
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var ws: WebSocket? = null
    private var retry: Job? = null
    private var attempt = 0
    @Volatile private var stopped = false

    actual fun start() {
        stopped = false
        connect()
    }

    private fun connect() {
        if (stopped) return
        ws = sharedOkHttp.newWebSocket(Request.Builder().url(url).build(), object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                attempt = 0
                ws = webSocket // newWebSocket мог ещё не вернуться
                onOpen()
            }

            override fun onMessage(webSocket: WebSocket, text: String) = onText(text)

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = scheduleRetry(webSocket)

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) = scheduleRetry(webSocket)
        })
    }

    private fun scheduleRetry(from: WebSocket) {
        if (stopped || from !== ws) return
        val wait = minOf(1000L shl minOf(attempt++, 4), 15_000L)
        retry = scope.launch {
            delay(wait)
            connect()
        }
    }

    actual fun send(text: String) {
        ws?.send(text)
    }

    actual fun stop() {
        stopped = true
        retry?.cancel()
        ws?.close(1000, null)
        ws = null
    }
}

/**
 * Cookie сайта (refreshToken, accessToken), сохранённые между запусками приложения — как в браузере.
 * Хранятся в приватных настройках приложения, другим приложениям недоступны.
 */
private class PersistentCookieJar(context: Context) : CookieJar {
    private val prefs: SharedPreferences = context.getSharedPreferences("cookies", Context.MODE_PRIVATE)
    private val cookies = mutableMapOf<String, Cookie>()

    init {
        val url = HttpUrl.Builder().scheme("https").host(SITE_URL.removePrefix("https://")).build()
        prefs.all.values.filterIsInstance<String>()
            .mapNotNull { Cookie.parse(url, it) }
            .forEach { cookies[key(it)] = it }
    }

    private fun key(c: Cookie) = "${c.domain}|${c.path}|${c.name}"

    @Synchronized
    override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
        val edit = prefs.edit()
        for (c in cookies) {
            val k = key(c)
            if (c.expiresAt <= System.currentTimeMillis()) {
                this.cookies.remove(k)
                edit.remove(k)
            } else {
                this.cookies[k] = c
                edit.putString(k, c.toString())
            }
        }
        edit.apply()
    }

    @Synchronized
    override fun loadForRequest(url: HttpUrl): List<Cookie> {
        val now = System.currentTimeMillis()
        cookies.values.removeAll { it.expiresAt <= now }
        return cookies.values.filter { it.matches(url) }
    }
}
