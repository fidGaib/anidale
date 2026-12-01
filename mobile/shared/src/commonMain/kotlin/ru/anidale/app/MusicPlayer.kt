package ru.anidale.app

import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable

/** Трек: один и тот же файл в разных профилях — один трек (сравниваем по file). */
@Serializable
data class Track(val id: Int, val title: String, val artist: String, val file: String) {
    val label: String get() = listOf(artist, title).filter { it.isNotBlank() }.joinToString(" — ")
}

/** repeat: 0 — нет, 1 — весь список, 2 — один трек. Время — в миллисекундах. */
data class PlayerState(
    val queue: List<Track> = emptyList(),
    val index: Int = -1,
    val playing: Boolean = false,
    val buffering: Boolean = false,
    val position: Long = 0,
    val duration: Long = 0,
    val shuffle: Boolean = false,
    val repeat: Int = 0,
) {
    val current: Track? get() = queue.getOrNull(index)
}

/**
 * Музыкальный плеер на всё приложение. На Android играет в фоне (служба с уведомлением,
 * кнопки на экране блокировки и в шторке, наушники), на iOS — пока нет.
 */
expect object MusicPlayer {
    val state: StateFlow<PlayerState>
    fun play(queue: List<Track>, index: Int)
    fun toggle()
    fun next()
    fun previous()
    fun seek(ms: Long)
    fun setShuffle(on: Boolean)
    fun setRepeat(mode: Int)
    fun stop()
}

/** Маленькое хранилище на устройстве: «Мне нравится», недавние, плейлисты. */
expect fun prefGet(key: String): String?

expect fun prefSet(key: String, value: String?)
