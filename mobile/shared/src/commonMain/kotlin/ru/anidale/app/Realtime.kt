package ru.anidale.app

import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** Событие сервера по WebSocket: {"type": "...", "data": ...}. */
data class RealtimeEvent(val type: String, val data: JsonElement)

/**
 * Соединение /ws с сайтом (сессия — та же cookie). Платформа даёт сам сокет:
 * на Android — OkHttp; переподключается сама, пока не вызван stop().
 */
expect class PlatformSocket(url: String, onOpen: () -> Unit, onText: (String) -> Unit) {
    fun start()
    fun stop()
    /** Отправить текст, если соединение открыто; иначе молча пропустить. */
    fun send(text: String)
}

/** Общий поток событий: экраны подписываются на нужные типы. */
object Realtime {
    private val json = Json { ignoreUnknownKeys = true }
    private val _events = MutableSharedFlow<RealtimeEvent>(extraBufferCapacity = 64, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val events: SharedFlow<RealtimeEvent> = _events.asSharedFlow()

    private var socket: PlatformSocket? = null
    /** За чьим «в сети» следим (открытый чат); сервер забывает подписку при обрыве — повторяем. */
    private var watched: Int? = null

    fun start() {
        if (socket != null) return
        // Сначала запоминаем сокет, потом подключаемся: onOpen шлёт подписку через него
        val s = PlatformSocket(
            SITE_URL.replaceFirst("https", "wss") + "/ws",
            onOpen = { watched?.let { send("watch", buildJsonObject { put("userId", it) }) } },
        ) { text ->
            runCatching {
                val obj = json.parseToJsonElement(text).jsonObject
                val type = obj["type"]?.jsonPrimitive?.content ?: return@runCatching
                _events.tryEmit(RealtimeEvent(type, obj["data"] ?: JsonNull))
            }
        }
        socket = s
        s.start()
    }

    fun stop() {
        socket?.stop()
        socket = null
    }

    fun send(type: String, data: JsonElement) {
        socket?.send(buildJsonObject { put("type", type); put("data", data) }.toString())
    }

    /** Следить за присутствием собеседника (null — перестать). */
    fun watch(userId: Int?) {
        watched = userId
        send("watch", buildJsonObject { if (userId != null) put("userId", userId) })
    }

    /** «Печатает…» собеседнику. */
    fun typing(to: Int) = send("typing", buildJsonObject { put("to", to) })
}
