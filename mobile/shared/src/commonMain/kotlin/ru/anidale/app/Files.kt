package ru.anidale.app

import kotlinx.datetime.TimeZone
import kotlinx.datetime.toLocalDateTime
import kotlin.time.Clock
import kotlin.time.Instant

/**
 * Адрес файла из хранилища. Всё идёт через сайт (/storage/...): nginx сам решает, отдать с диска
 * или из бакета, и проверяет права — для вложений сообщений нужна cookie сессии.
 */
fun storageUrl(path: String): String = "$SITE_URL/storage/${path.trimStart('/')}"

/**
 * Аватар или обложка: путь хранилища "avatars/ab/abcd" → вариант 480 px в webp; свои картинки сайта
 * ("/avatars/default-1.svg") и полные ссылки — как есть.
 */
fun avatarUrl(avatar: String?): String? = when {
    avatar.isNullOrBlank() -> null
    avatar.startsWith("http") -> avatar
    avatar.startsWith("/") -> SITE_URL + avatar
    avatar.split('/').size == 3 -> storageUrl("$avatar-480.webp")
    else -> SITE_URL + "/" + avatar
}

/** Картинка вложения: превью (thumb) или сама картинка, пути без расширения. */
fun imageUrl(path: String): String = storageUrl("$path.webp")

/** Время для списка и сообщений: сегодня — «14:05», раньше — «12.11», в прошлом году — «12.11.25». */
fun shortTime(ms: Long): String {
    val zone = TimeZone.currentSystemDefault()
    val t = Instant.fromEpochMilliseconds(ms).toLocalDateTime(zone)
    val now = Clock.System.now().toLocalDateTime(zone)
    fun two(n: Int) = n.toString().padStart(2, '0')
    return when {
        t.date == now.date -> "${two(t.hour)}:${two(t.minute)}"
        t.year == now.year -> "${two(t.day)}.${two(t.month.ordinal + 1)}"
        else -> "${two(t.day)}.${two(t.month.ordinal + 1)}.${two(t.year % 100)}"
    }
}

/** Время внутри пузыря сообщения — всегда «14:05». */
fun clockTime(ms: Long): String {
    val t = Instant.fromEpochMilliseconds(ms).toLocalDateTime(TimeZone.currentSystemDefault())
    return "${t.hour.toString().padStart(2, '0')}:${t.minute.toString().padStart(2, '0')}"
}
