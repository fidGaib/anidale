package ru.anidale.app

import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class ChatModelsTest {
    private fun json(s: String) = Json.parseToJsonElement(s)

    @Test
    fun parsesSocketMessageWithIsoDate() {
        val m = parseWsMessage(
            json(
                """{"message":{"id":7,"text":"Привет","date":"2026-12-01T10:15:30.123Z","senderId":2,"recipientId":3,
                "editedAt":null,"forwardedFrom":null,"replyToId":null,"replyTo":null,
                "attachments":[{"id":1,"kind":"image","name":"a.jpg","size":10,"file":"messages/images/ab/cd","thumb":"messages/images/ab/cd-s","width":800,"height":600,"original":"","originalSize":0}],
                "reactions":[]}}""",
            ),
        )
        assertNotNull(m)
        assertEquals(7, m.id)
        assertEquals(1_796_120_130_123L, m.date)
        assertEquals(false, m.edited)
        assertEquals("image", m.attachments.single().kind)
    }

    @Test
    fun acceptsMillisecondDatesAndRejectsGarbage() {
        val m = parseWsMessage(json("""{"message":{"id":1,"date":1700000000000,"senderId":1,"recipientId":2}}"""))
        assertEquals(1_700_000_000_000L, m?.date)
        assertNull(parseWsMessage(json("""{"message":{"id":"x"}}""")))
    }

    @Test
    fun albumRowsAlwaysFillSixColumns() {
        for (n in 1..10) {
            val total = (0 until n).sumOf { albumSpan(n, it) }
            assertEquals(0, total % 6, "n=$n")
        }
        assertEquals(listOf(3, 3, 2, 2, 2), (0 until 5).map { albumSpan(5, it) })
    }

    @Test
    fun avatarUrls() {
        assertEquals("$SITE_URL/avatars/default-1.svg", avatarUrl("/avatars/default-1.svg"))
        assertEquals("$SITE_URL/storage/avatars/d6/d672-480.webp", avatarUrl("avatars/d6/d672"))
        assertNull(avatarUrl(""))
    }
}
