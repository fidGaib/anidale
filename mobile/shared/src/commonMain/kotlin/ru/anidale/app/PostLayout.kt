package ru.anidale.app

import kotlinx.datetime.LocalDate
import kotlinx.datetime.TimeZone
import kotlinx.datetime.toLocalDateTime
import kotlin.time.Clock
import kotlin.time.Instant

/*
 * Раскладка картинок записи и подписи времени — как на сайте (entities/post/grid.ts, shared/lib/time.ts).
 * Чистые функции: проверяются тестами без интерфейса.
 */

/** Сколько картинок показывает сетка; остальные — «+N» на последней. */
const val GRID_MAX = 10

/** Сколько картинок в каждом ряду сетки: ряды по 2–3, три — одна крупная и две под ней. */
fun gridRowSizes(count: Int): List<Int> {
    val n = count.coerceIn(0, GRID_MAX)
    if (n == 0) return emptyList()
    if (n <= 2) return listOf(n)
    if (n == 3) return listOf(1, 2)
    val rows = mutableListOf<Int>()
    var rest = n
    // Остаток от деления на 3 раздаём первым рядам по 2, чтобы ни один ряд не остался с одной картинкой
    when (n % 3) {
        1 -> { rows += listOf(2, 2); rest -= 4 }
        2 -> { rows += 2; rest -= 2 }
    }
    while (rest > 0) { rows += 3; rest -= 3 }
    return rows
}

/** Соотношение сторон для сетки: без размеров — квадрат; слишком узкие и широкие ограничены. */
fun gridRatio(width: Int, height: Int): Float =
    if (width <= 0 || height <= 0) 1f else (width.toFloat() / height).coerceIn(0.6f, 1.8f)

data class GridCell(val index: Int, val ratio: Float)

/** Ряд сетки: картинки делят ширину по своим пропорциям, aspect — соотношение сторон всего ряда. */
data class GridRow(val cells: List<GridCell>, val aspect: Float)

/** Ряды сетки без пустых мест, как во ВКонтакте: ширина картинки в ряду пропорциональна её соотношению сторон. */
fun gridRows(ratios: List<Float>): List<GridRow> {
    var index = 0
    return gridRowSizes(ratios.size).map { size ->
        val cells = ratios.subList(index, index + size).mapIndexed { i, r -> GridCell(index + i, r) }
        index += size
        var aspect = cells.sumOf { it.ratio.toDouble() }.toFloat()
        // Одна картинка в ряду — не выше квадрата и не ниже 2:1
        if (cells.size == 1) aspect = aspect.coerceIn(1f, 2f)
        GridRow(cells, aspect)
    }
}

/** Высота слайдера — по пропорциям первого фото: от 4:5 (портрет) до 16:9. */
fun sliderAspect(width: Int, height: Int): Float =
    (if (width > 0 && height > 0) width.toFloat() / height else 4f / 3f).coerceIn(4f / 5f, 16f / 9f)

private val MonthsGenitive = listOf(
    "января", "февраля", "марта", "апреля", "мая", "июня",
    "июля", "августа", "сентября", "октября", "ноября", "декабря",
)

/**
 * Время записи как на сайте (и во ВКонтакте): «только что», «5 мин назад», «6 ч назад»,
 * «сегодня в 14:07», «вчера в 14:07», «12 мая в 14:07» (с годом, если он не текущий).
 */
fun formatAgo(ms: Long, now: Long = Clock.System.now().toEpochMilliseconds(), zone: TimeZone = TimeZone.currentSystemDefault()): String {
    if (ms <= 0) return ""
    val minutes = (now - ms) / 60_000
    if (minutes < 1) return "только что"
    if (minutes < 60) return "$minutes мин назад"
    if (minutes < 12 * 60) return "${minutes / 60} ч назад"
    val t = Instant.fromEpochMilliseconds(ms).toLocalDateTime(zone)
    val today = Instant.fromEpochMilliseconds(now).toLocalDateTime(zone).date
    val time = "${t.hour.toString().padStart(2, '0')}:${t.minute.toString().padStart(2, '0')}"
    val days = (today.toEpochDays() - t.date.toEpochDays()).toLong()
    return when (days) {
        0L -> "сегодня в $time"
        1L -> "вчера в $time"
        else -> "${dayMonth(t.date)}${if (t.year != today.year) " ${t.year}" else ""} в $time"
    }
}

private fun dayMonth(d: LocalDate) = "${d.day} ${MonthsGenitive[d.month.ordinal]}"

/** Дата рождения для профиля: «5 мая 2001». */
fun birthLabel(ms: Long?, zone: TimeZone = TimeZone.currentSystemDefault()): String {
    if (ms == null || ms == 0L) return ""
    val d = Instant.fromEpochMilliseconds(ms).toLocalDateTime(zone).date
    return "${dayMonth(d)} ${d.year}"
}

/** Строка блока «Подробнее» профиля; link — только для http(s)-сайта. */
data class DetailRow(val key: String, val label: String, val value: String, val link: String? = null)

private val SafeLink = Regex("^https?://\\S+$", RegexOption.IGNORE_CASE)

/** Заполненные поля профиля в порядке сайта (widgets/profile/details-model.ts). */
fun buildDetails(birth: String, city: String, work: String, education: String, website: String, about: String): List<DetailRow> =
    listOf(
        Triple("birth", "День рождения", birth),
        Triple("city", "Город", city),
        Triple("work", "Место работы", work),
        Triple("education", "Образование", education),
        Triple("website", "Сайт", website),
        Triple("about", "О себе", about),
    ).mapNotNull { (key, label, raw) ->
        val value = raw.trim()
        if (value.isEmpty()) null
        else DetailRow(key, label, value, if (key == "website" && SafeLink.matches(value)) value else null)
    }
