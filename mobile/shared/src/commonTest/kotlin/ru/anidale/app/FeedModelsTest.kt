package ru.anidale.app

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class FeedModelsTest {
    @Test
    fun votersWordAgreesWithNumber() {
        assertEquals("голос", votersWord(1))
        assertEquals("голоса", votersWord(3))
        assertEquals("голосов", votersWord(5))
        assertEquals("голосов", votersWord(11))
        assertEquals("голосов", votersWord(112))
        assertEquals("голос", votersWord(21))
    }

    @Test
    fun compactCounts() {
        assertEquals("999", compactCount(999))
        assertEquals("1,2 тыс.", compactCount(1234))
        assertEquals("1 тыс.", compactCount(1000))
        assertEquals("15 тыс.", compactCount(15_500))
    }

    @Test
    fun pollShowsResultsAfterVoteOrWhenClosed() {
        val base = PollModel(1, "?", false, false, false, null, 0, emptyList(), listOf(PollOptionModel(1, "а", 0)))
        assertFalse(base.showResults)
        assertTrue(base.copy(myVotes = listOf(1)).showResults)
        assertTrue(base.copy(closed = true).showResults)
    }
}
