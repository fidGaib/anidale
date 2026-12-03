package ru.anidale.app

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** Тема приложения: как в системе, светлая или тёмная. Запоминается на устройстве. */
enum class ThemeMode(val title: String) { System("Как в системе"), Light("Светлая"), Dark("Тёмная") }

object ThemeSettings {
    var mode by mutableStateOf(runCatching { ThemeMode.valueOf(prefGet("theme") ?: "") }.getOrDefault(ThemeMode.System))
        private set

    fun set(m: ThemeMode) {
        mode = m
        prefSet("theme", m.name)
    }

    /** Переключатель «Тёмный режим», как на сайте: тёмная ↔ светлая. */
    fun toggle(darkNow: Boolean) = set(if (darkNow) ThemeMode.Light else ThemeMode.Dark)
}

@Composable
fun isDarkTheme(): Boolean = when (ThemeSettings.mode) {
    ThemeMode.System -> isSystemInDarkTheme()
    ThemeMode.Light -> false
    ThemeMode.Dark -> true
}

/** Цвет значков строки состояния и панели навигации под тему приложения (светлые на тёмном и наоборот). */
@Composable
expect fun SystemBarsTheme(dark: Boolean)
