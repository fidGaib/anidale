package ru.anidale.app

import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.sin

/*
 * Модель редактора историй — как на сайте (features/stories/editor/model.ts).
 * Координаты элементов — доли холста 0..1, размеры — в пикселях холста 1080×1920.
 */

const val STORY_W = 1080
const val STORY_H = 1920

/** Цветокоррекция в процентах, 100 — без изменений. */
data class StoryAdjust(val brightness: Int = 100, val contrast: Int = 100, val saturate: Int = 100)

/** Пресет фильтра: шаги в порядке CSS (grayscale, sepia, saturate, hue-rotate, brightness, contrast). */
data class StoryFilter(val id: String, val name: String, val ops: List<Pair<String, Float>>)

val StoryFilters = listOf(
    StoryFilter("none", "Без фильтра", emptyList()),
    StoryFilter("bw", "Ч/б", listOf("grayscale" to 1f)),
    StoryFilter("sepia", "Сепия", listOf("sepia" to 0.85f)),
    StoryFilter("warm", "Тёплый", listOf("sepia" to 0.3f, "saturate" to 1.3f, "brightness" to 1.03f)),
    StoryFilter("cool", "Холодный", listOf("hue" to -18f, "saturate" to 1.15f, "brightness" to 1.02f)),
    StoryFilter("fade", "Выцветший", listOf("contrast" to 0.85f, "brightness" to 1.12f, "saturate" to 0.8f)),
    StoryFilter("vivid", "Яркий", listOf("saturate" to 1.7f, "contrast" to 1.1f)),
)

/** Градиенты для историй без фото: от, до (ARGB). */
val StoryBackgrounds: List<Pair<Long, Long>> = listOf(
    0xFFFF512F to 0xFFDD2476,
    0xFF4776E6 to 0xFF8E54E9,
    0xFF11998E to 0xFF38EF7D,
    0xFFF7971E to 0xFFFFD200,
    0xFF232526 to 0xFF414345,
    0xFF00C6FF to 0xFF0072FF,
    0xFFEE9CA7 to 0xFFFFDDE1,
    0xFF1D2B64 to 0xFFF8CDDA,
)

val StoryColors: List<Long> = listOf(0xFFFFFFFF, 0xFF000000, 0xFFFF3B30, 0xFFFF9500, 0xFFFFD60A, 0xFF34C759, 0xFF0A84FF, 0xFFBF5AF2)

val StoryStickers = "😀 😂 😍 😎 🥳 😭 😡 🤔 👍 👏 🙏 💪 ❤️ 🔥 ✨ ⭐ 🎉 🎁 💯 🌈 ☀️ 🌙 ❄️ 🌸 🍕 🍔 🍰 ☕ 🎵 📷 🚗 ✈️ 🐱 🐶 🦊 🐼 ⚽ 🎮 💡 📍".split(' ')

/** Надпись или стикер на истории. */
data class StoryItem(
    val id: Int,
    val sticker: Boolean,
    /** Текст надписи или эмодзи стикера. */
    val text: String,
    val x: Float,
    val y: Float,
    /** Размер шрифта / стикера в px холста. */
    val size: Float,
    val color: Long = 0xFFFFFFFF,
)

data class StoryStroke(val color: Long, val width: Float, val points: List<Pair<Float, Float>>)

fun textLines(text: String) = text.split('\n')

/** Половина ширины и высоты элемента в долях холста (приблизительно — для попадания пальцем). */
fun itemHalfExtent(item: StoryItem): Pair<Float, Float> {
    if (item.sticker) return item.size / 2 / STORY_W to item.size / 2 / STORY_H
    val lines = textLines(item.text)
    val longest = maxOf(1, lines.maxOf { it.length })
    return longest * item.size * 0.55f / 2 / STORY_W to lines.size * item.size * 1.2f / 2 / STORY_H
}

/** Верхний (последний добавленный) элемент под точкой. */
fun hitItem(items: List<StoryItem>, x: Float, y: Float): StoryItem? = items.lastOrNull { item ->
    val (w, h) = itemHalfExtent(item)
    abs(x - item.x) <= w && abs(y - item.y) <= h
}

fun moveItem(items: List<StoryItem>, id: Int, x: Float, y: Float) =
    items.map { if (it.id == id) it.copy(x = x.coerceIn(0f, 1f), y = y.coerceIn(0f, 1f)) else it }

fun nextItemId(items: List<StoryItem>) = (items.maxOfOrNull { it.id } ?: 0) + 1

fun newText(items: List<StoryItem>, text: String = "Текст") = StoryItem(nextItemId(items), false, text, 0.5f, 0.5f, 96f)

fun newSticker(items: List<StoryItem>, emoji: String) = StoryItem(nextItemId(items), true, emoji, 0.5f, 0.5f, 220f)

/** Публиковать можно фото; фон — когда на нём что-то есть. */
fun canPublishStory(hasPhoto: Boolean, hasBackground: Boolean, items: List<StoryItem>, strokes: List<StoryStroke>): Boolean =
    hasPhoto || (hasBackground && (items.any { it.sticker || it.text.isNotBlank() } || strokes.isNotEmpty()))

/*
 * Фильтры CSS как цветовые матрицы 3×4 (строки r, g, b; столбцы r, g, b, сдвиг 0..255) — формулы из спецификации
 * Filter Effects, так что приложение красит так же, как браузер на сайте.
 */

private fun linear(m: FloatArray) = floatArrayOf(m[0], m[1], m[2], 0f, m[3], m[4], m[5], 0f, m[6], m[7], m[8], 0f)

private fun opMatrix(op: String, a: Float): FloatArray {
    val n = 1 - a
    return when (op) {
        "grayscale" -> linear(floatArrayOf(
            0.2126f + 0.7874f * n, 0.7152f - 0.7152f * n, 0.0722f - 0.0722f * n,
            0.2126f - 0.2126f * n, 0.7152f + 0.2848f * n, 0.0722f - 0.0722f * n,
            0.2126f - 0.2126f * n, 0.7152f - 0.7152f * n, 0.0722f + 0.9278f * n,
        ))
        "sepia" -> linear(floatArrayOf(
            0.393f + 0.607f * n, 0.769f - 0.769f * n, 0.189f - 0.189f * n,
            0.349f - 0.349f * n, 0.686f + 0.314f * n, 0.168f - 0.168f * n,
            0.272f - 0.272f * n, 0.534f - 0.534f * n, 0.131f + 0.869f * n,
        ))
        "saturate" -> linear(floatArrayOf(
            0.213f + 0.787f * a, 0.715f - 0.715f * a, 0.072f - 0.072f * a,
            0.213f - 0.213f * a, 0.715f + 0.285f * a, 0.072f - 0.072f * a,
            0.213f - 0.213f * a, 0.715f - 0.715f * a, 0.072f + 0.928f * a,
        ))
        "hue" -> {
            val r = a * PI.toFloat() / 180f
            val c = cos(r)
            val s = sin(r)
            linear(floatArrayOf(
                0.213f + c * 0.787f - s * 0.213f, 0.715f - c * 0.715f - s * 0.715f, 0.072f - c * 0.072f + s * 0.928f,
                0.213f - c * 0.213f + s * 0.143f, 0.715f + c * 0.285f + s * 0.140f, 0.072f - c * 0.072f - s * 0.283f,
                0.213f - c * 0.213f - s * 0.787f, 0.715f - c * 0.715f + s * 0.715f, 0.072f + c * 0.928f + s * 0.072f,
            ))
        }
        "brightness" -> floatArrayOf(a, 0f, 0f, 0f, 0f, a, 0f, 0f, 0f, 0f, a, 0f)
        "contrast" -> {
            val o = (0.5f - 0.5f * a) * 255f
            floatArrayOf(a, 0f, 0f, o, 0f, a, 0f, o, 0f, 0f, a, o)
        }
        else -> IDENTITY
    }
}

private val IDENTITY = floatArrayOf(1f, 0f, 0f, 0f, 0f, 1f, 0f, 0f, 0f, 0f, 1f, 0f)

/** Сначала b, потом a: (a ∘ b)(v) = a(b(v)). */
private fun compose(a: FloatArray, b: FloatArray): FloatArray {
    val out = FloatArray(12)
    for (row in 0..2) {
        for (col in 0..2) out[row * 4 + col] = (0..2).sumOf { k -> (a[row * 4 + k] * b[k * 4 + col]).toDouble() }.toFloat()
        out[row * 4 + 3] = (0..2).sumOf { k -> (a[row * 4 + k] * b[k * 4 + 3]).toDouble() }.toFloat() + a[row * 4 + 3]
    }
    return out
}

/** Пресет и ручная цветокоррекция одной матрицей 3×4; null — без изменений. */
fun storyMatrix(presetId: String, adjust: StoryAdjust): FloatArray? {
    val ops = (StoryFilters.firstOrNull { it.id == presetId }?.ops ?: emptyList()) + listOfNotNull(
        if (adjust.brightness != 100) "brightness" to adjust.brightness / 100f else null,
        if (adjust.contrast != 100) "contrast" to adjust.contrast / 100f else null,
        if (adjust.saturate != 100) "saturate" to adjust.saturate / 100f else null,
    )
    if (ops.isEmpty()) return null
    return ops.fold(IDENTITY) { acc, (op, a) -> compose(opMatrix(op, a), acc) }
}

/** Применить матрицу к цвету 0..255 — для тестов и проверки. */
fun applyMatrix(m: FloatArray, r: Float, g: Float, b: Float): Triple<Float, Float, Float> {
    fun row(i: Int) = (m[i * 4] * r + m[i * 4 + 1] * g + m[i * 4 + 2] * b + m[i * 4 + 3]).coerceIn(0f, 255f)
    return Triple(row(0), row(1), row(2))
}
