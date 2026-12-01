// Приложение для Android: только точка входа, всё остальное — в модуле shared
plugins {
    alias(libs.plugins.androidApplication)
    alias(libs.plugins.composeCompiler)
}

/**
 * Настройки Firebase для push-уведомлений — из google-services.json (скачивается в консоли Firebase
 * и кладётся рядом с этим файлом). Плагин google-services не нужен: читаем четыре поля сами.
 * Нет файла — приложение собирается без push.
 */
val firebase: Map<String, String> = run {
    val f = file("google-services.json")
    if (!f.exists()) return@run emptyMap()
    @Suppress("UNCHECKED_CAST")
    val json = groovy.json.JsonSlurper().parse(f) as Map<String, Any?>
    val info = json["project_info"] as Map<String, Any?>
    val clients = json["client"] as List<Map<String, Any?>>
    val client = clients.firstOrNull {
        val ci = it["client_info"] as Map<String, Any?>
        (ci["android_client_info"] as Map<String, Any?>)["package_name"] == "ru.anidale.app"
    } ?: error("В google-services.json нет приложения ru.anidale.app")
    val ci = client["client_info"] as Map<String, Any?>
    val keys = client["api_key"] as List<Map<String, Any?>>
    mapOf(
        "PROJECT_ID" to info["project_id"].toString(),
        "SENDER_ID" to info["project_number"].toString(),
        "APP_ID" to ci["mobilesdk_app_id"].toString(),
        "API_KEY" to keys.first()["current_key"].toString(),
    )
}

android {
    namespace = "ru.anidale.android"
    compileSdk = libs.versions.android.compileSdk.get().toInt()

    defaultConfig {
        applicationId = "ru.anidale.app"
        minSdk = libs.versions.android.minSdk.get().toInt()
        targetSdk = libs.versions.android.targetSdk.get().toInt()
        versionCode = 1
        versionName = "0.1.0"
        listOf("PROJECT_ID", "SENDER_ID", "APP_ID", "API_KEY").forEach { k ->
            buildConfigField("String", "FIREBASE_$k", "\"${firebase[k].orEmpty()}\"")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
    }
}

dependencies {
    implementation(project(":shared"))
    implementation(libs.androidx.activity.compose)
}
