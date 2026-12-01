package ru.anidale.app

import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** Событие сервера по WebSocket: {"type": "...", "data": ...}. */
data class RealtimeEvent(val type: String, val data: JsonElement)

/**
 * Соединение /ws с сайтом (сессия — та же cookie). Платформа даёт сам сокет:
 * на Android — OkHttp; переподключается сама, пока не вызван stop().
 */
expect class PlatformSocket(url: String, onText: (String) -> Unit) {
    fun start()
    fun stop()
}

/** Общий поток событий: экраны подписываются на нужные типы. */
object Realtime {
    private val json = Json { ignoreUnknownKeys = true }
    private val _events = MutableSharedFlow<RealtimeEvent>(extraBufferCapacity = 64, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val events: SharedFlow<RealtimeEvent> = _events.asSharedFlow()

    private var socket: PlatformSocket? = null

    fun start() {
        if (socket != null) return
        socket = PlatformSocket(SITE_URL.replaceFirst("https", "wss") + "/ws") { text ->
            runCatching {
                val obj = json.parseToJsonElement(text).jsonObject
                val type = obj["type"]?.jsonPrimitive?.content ?: return@runCatching
                _events.tryEmit(RealtimeEvent(type, obj["data"] ?: JsonNull))
            }
        }.also { it.start() }
    }

    fun stop() {
        socket?.stop()
        socket = null
    }
}
