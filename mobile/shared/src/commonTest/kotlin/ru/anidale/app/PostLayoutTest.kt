package ru.anidale.app

import kotlinx.datetime.LocalDateTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.toInstant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class PostLayoutTest {
    @Test
    fun gridRowsNeverLeaveOneImageAlone() {
        assertEquals(emptyList(), gridRowSizes(0))
        assertEquals(listOf(1), gridRowSizes(1))
        assertEquals(listOf(2), gridRowSizes(2))
        assertEquals(listOf(1, 2), gridRowSizes(3))
        assertEquals(listOf(2, 2), gridRowSizes(4))
        assertEquals(listOf(2, 3), gridRowSizes(5))
        assertEquals(listOf(3, 3), gridRowSizes(6))
        assertEquals(listOf(2, 2, 3), gridRowSizes(7))
        // Больше десяти — показываются первые десять
        assertEquals(listOf(2, 2, 3, 3), gridRowSizes(15))
    }

    @Test
    fun gridRowAspectIsSumOfRatios() {
        val rows = gridRows(listOf(1f, 1.5f, 0.6f))
        assertEquals(2, rows.size)
        assertEquals(listOf(0), rows[0].cells.map { it.index })
        // Одна картинка в ряду — не выше квадрата
        assertEquals(1f, rows[0].aspect)
        assertEquals(2.1f, rows[1].aspect, 0.001f)
        assertEquals(listOf(1, 2), rows[1].cells.map { it.index })
    }

    @Test
    fun ratiosAreClamped() {
        assertEquals(1f, gridRatio(0, 0))
        assertEquals(1.8f, gridRatio(4000, 1000))
        assertEquals(0.6f, gridRatio(100, 1000))
        assertEquals(16f / 9f, sliderAspect(3000, 1000))
        assertEquals(4f / 5f, sliderAspect(1000, 3000))
        assertEquals(4f / 3f, sliderAspect(0, 0))
    }

    @Test
    fun agoLikeSite() {
        val zone = TimeZone.UTC
        fun at(y: Int, m: Int, d: Int, h: Int, min: Int) = LocalDateTime(y, m, d, h, min).toInstant(zone).toEpochMilliseconds()
        val now = at(2026, 12, 6, 20, 0)
        assertEquals("", formatAgo(0, now, zone))
        assertEquals("только что", formatAgo(now - 20_000, now, zone))
        assertEquals("5 мин назад", formatAgo(now - 5 * 60_000, now, zone))
        assertEquals("6 ч назад", formatAgo(now - 6 * 3_600_000, now, zone))
        assertEquals("сегодня в 07:05", formatAgo(at(2026, 12, 6, 7, 5), now, zone))
        assertEquals("вчера в 14:07", formatAgo(at(2026, 12, 5, 14, 7), now, zone))
        assertEquals("12 мая в 14:07", formatAgo(at(2026, 5, 12, 14, 7), now, zone))
        assertEquals("3 января 2025 в 09:30", formatAgo(at(2025, 1, 3, 9, 30), now, zone))
    }

    @Test
    fun detailsInSiteOrderWithSafeLinks() {
        val rows = buildDetails("5 мая 2001", " Казань ", "", "", "https://anidale.ru", "привет")
        assertEquals(listOf("birth", "city", "website", "about"), rows.map { it.key })
        assertEquals("Казань", rows[1].value)
        assertEquals("https://anidale.ru", rows[2].link)
        assertNull(buildDetails("", "", "", "", "javascript:alert(1)", "")[0].link)
    }
}
