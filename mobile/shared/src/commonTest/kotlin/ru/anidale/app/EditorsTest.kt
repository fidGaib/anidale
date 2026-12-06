package ru.anidale.app

import kotlin.math.abs
import kotlin.math.hypot
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class EditorsTest {
    private fun near(a: Float, b: Float, eps: Float = 0.01f) = assertTrue(abs(a - b) < eps, "$a ≠ $b")

    @Test
    fun cropStartsCoveringCircle() {
        val v = initialCropView(2000, 1000, 100f)
        near(0.2f, v.scale)
        assertEquals(0f, v.x)
    }

    @Test
    fun cropNeverShowsEmptySpace() {
        // Слишком мелко — масштаб поднимается до минимального
        assertEquals(minCropScale(1000, 1000, 100f), clampCropView(CropView(0f, 0f, 0.01f, 0f), 1000, 1000, 100f).scale)
        // Сдвиг дальше края — упирается: круг остаётся внутри картинки
        val v = clampCropView(CropView(5000f, 0f, 0.4f, 0f), 1000, 1000, 100f)
        near(100f, v.x) // 1000 * 0.4 / 2 - 100
        // Повёрнутая картинка: центр круга в её осях тоже в пределах
        val r = clampCropView(CropView(5000f, 5000f, 0.4f, 45f), 1000, 1000, 100f)
        val local = rotatePoint(-r.x, -r.y, -45f)
        assertTrue(abs(local.x) <= 100.5f && abs(local.y) <= 100.5f)
    }

    @Test
    fun zoomAndRotateKeepPivot() {
        val z = zoomCropAt(CropView(10f, 0f, 1f, 0f), 2f, 10f, 0f)
        assertEquals(10f, z.x)
        assertEquals(2f, z.scale)
        val r = rotateCropAt(CropView(10f, 0f, 1f, 0f), 90f, 0f, 0f)
        near(0f, r.x)
        near(10f, r.y)
        near(10f, hypot(r.x, r.y))
        near(-10f, fineAngle(80f))
        near(5f, fineAngle(185f))
    }

    @Test
    fun storyItemsHitMoveAndPublish() {
        val text = newText(emptyList())
        val sticker = newSticker(listOf(text), "🔥")
        assertEquals(2, sticker.id)
        // Сверху — последний добавленный
        assertEquals(sticker, hitItem(listOf(text, sticker), 0.5f, 0.5f))
        assertNull(hitItem(listOf(text, sticker), 0.05f, 0.05f))
        val moved = moveItem(listOf(text), text.id, 2f, -1f).single()
        assertEquals(1f, moved.x)
        assertEquals(0f, moved.y)
        assertTrue(canPublishStory(true, false, emptyList(), emptyList()))
        assertFalse(canPublishStory(false, true, listOf(text.copy(text = " ")), emptyList()))
        assertTrue(canPublishStory(false, true, listOf(text), emptyList()))
        assertTrue(canPublishStory(false, true, emptyList(), listOf(StoryStroke(0xFFFFFFFF, 10f, listOf(0f to 0f)))))
    }

    @Test
    fun filtersMatchCss() {
        assertNull(storyMatrix("none", StoryAdjust()))
        // Ч/б: все каналы равны яркости
        val (r, g, b) = applyMatrix(storyMatrix("bw", StoryAdjust())!!, 255f, 0f, 0f)
        near(r, g)
        near(g, b)
        near(0.2126f * 255, r, 0.5f)
        // Яркость 150% и контраст 50%: серый 100 → 150 → 139
        val (gray) = applyMatrix(storyMatrix("none", StoryAdjust(brightness = 150, contrast = 50))!!, 100f, 100f, 100f)
        near(150f * 0.5f + 63.75f, gray, 0.5f)
        // Насыщенность 0 — серый
        val (sr, sg, _) = applyMatrix(storyMatrix("none", StoryAdjust(saturate = 0))!!, 0f, 255f, 0f)
        near(sr, sg)
    }
}
