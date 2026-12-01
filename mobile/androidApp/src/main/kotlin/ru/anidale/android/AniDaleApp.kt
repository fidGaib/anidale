package ru.anidale.android

import android.app.Application
import ru.anidale.app.initPlatform
import ru.anidale.app.initPush

/** Старт процесса (в том числе ради push при закрытом приложении): контекст и Firebase. */
class AniDaleApp : Application() {
    override fun onCreate() {
        super.onCreate()
        initPlatform(this)
        initPush(this, BuildConfig.FIREBASE_API_KEY, BuildConfig.FIREBASE_APP_ID, BuildConfig.FIREBASE_PROJECT_ID, BuildConfig.FIREBASE_SENDER_ID)
    }
}
