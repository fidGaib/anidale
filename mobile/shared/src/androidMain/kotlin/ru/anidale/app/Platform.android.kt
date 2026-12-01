package ru.anidale.app

import android.content.Context
import android.content.SharedPreferences
import com.apollographql.apollo.network.http.DefaultHttpEngine
import com.apollographql.apollo.network.http.HttpEngine
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl
import okhttp3.OkHttpClient

private lateinit var appContext: Context

/** Вызывается один раз из MainActivity: нужен контекст, чтобы сохранять cookie сессии. */
fun initPlatform(context: Context) {
    appContext = context.applicationContext
}

// Клиент создаётся лениво, при первом запросе (не в главном потоке)
actual fun platformHttpEngine(): HttpEngine =
    DefaultHttpEngine { OkHttpClient.Builder().cookieJar(PersistentCookieJar(appContext)).build() }

/**
 * Cookie сайта (refreshToken, accessToken), сохранённые между запусками приложения — как в браузере.
 * Хранятся в приватных настройках приложения, другим приложениям недоступны.
 */
private class PersistentCookieJar(context: Context) : CookieJar {
    private val prefs: SharedPreferences = context.getSharedPreferences("cookies", Context.MODE_PRIVATE)
    private val cookies = mutableMapOf<String, Cookie>()

    init {
        val url = HttpUrl.Builder().scheme("https").host(SITE_URL.removePrefix("https://")).build()
        prefs.all.values.filterIsInstance<String>()
            .mapNotNull { Cookie.parse(url, it) }
            .forEach { cookies[key(it)] = it }
    }

    private fun key(c: Cookie) = "${c.domain}|${c.path}|${c.name}"

    @Synchronized
    override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
        val edit = prefs.edit()
        for (c in cookies) {
            val k = key(c)
            if (c.expiresAt <= System.currentTimeMillis()) {
                this.cookies.remove(k)
                edit.remove(k)
            } else {
                this.cookies[k] = c
                edit.putString(k, c.toString())
            }
        }
        edit.apply()
    }

    @Synchronized
    override fun loadForRequest(url: HttpUrl): List<Cookie> {
        val now = System.currentTimeMillis()
        cookies.values.removeAll { it.expiresAt <= now }
        return cookies.values.filter { it.matches(url) }
    }
}
