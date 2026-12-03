// Общий модуль: интерфейс на Compose Multiplatform, GraphQL (Apollo), логика. Собирается под Android и iOS.
plugins {
    alias(libs.plugins.kotlinMultiplatform)
    alias(libs.plugins.androidKmpLibrary)
    alias(libs.plugins.composeMultiplatform)
    alias(libs.plugins.composeCompiler)
    alias(libs.plugins.kotlinSerialization)
    alias(libs.plugins.apollo)
}

kotlin {
    compilerOptions {
        // expect/actual-классы (PlatformSocket) — пока Beta в Kotlin
        freeCompilerArgs.add("-Xexpect-actual-classes")
    }

    android {
        namespace = "ru.anidale.shared"
        compileSdk = libs.versions.android.compileSdk.get().toInt()
        minSdk = libs.versions.android.minSdk.get().toInt()
        // Тесты общего кода запускаются на компьютере (JVM), без эмулятора
        withHostTest {}
        // Ресурсы Compose (шрифты) кладутся в APK как Android-ассеты
        androidResources { enable = true }
    }

    // iOS собирается только на Mac; на Windows эти цели пропускаются
    listOf(iosArm64(), iosSimulatorArm64()).forEach { target ->
        target.binaries.framework {
            baseName = "Shared"
            isStatic = true
        }
    }

    sourceSets {
        commonMain.dependencies {
            implementation(libs.compose.runtime)
            implementation(libs.compose.foundation)
            implementation(libs.compose.material3)
            implementation(libs.compose.ui)
            // Шрифт сайта (Carlito — свободная замена Calibri) в composeResources/font
            implementation(libs.compose.resources)
            implementation(libs.androidx.lifecycle.viewmodel.compose)
            implementation(libs.apollo.runtime)
            implementation(libs.kotlinx.coroutines.core)
            implementation(libs.kotlinx.serialization.json)
            implementation(libs.kotlinx.datetime)
            implementation(libs.coil.compose)
            implementation(libs.coil.svg)
            implementation(libs.navigation.compose)
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
        }
        androidMain.dependencies {
            implementation(libs.okhttp)
            // Системный выбор фото и видео (ActivityResult)
            implementation(libs.androidx.activity.compose)
            implementation(libs.coil.network.okhttp)
            // Видео: родной плеер Android (ExoPlayer), сеть — тот же OkHttp с cookie сессии
            implementation(libs.media3.exoplayer)
            implementation(libs.media3.ui)
            implementation(libs.media3.datasource.okhttp)
            implementation(libs.media3.hls)
            implementation(libs.media3.session)
            implementation(libs.firebase.messaging)
        }
    }
}

// Типы и запросы GraphQL генерируются из той же схемы, что у сервера и сайта
apollo {
    service("anidale") {
        packageName.set("ru.anidale.app.graphql")
        schemaFiles.from(fileTree("../../server-go/graph/schema") { include("*.graphqls") })
        mapScalarToUpload("File")
        // Date — миллисекунды числом
        mapScalar("Date", "kotlin.Long", "com.apollographql.apollo.api.LongAdapter")
    }
}

compose.resources {
    packageOfResClass = "ru.anidale.app.resources"
    generateResClass = always
}
