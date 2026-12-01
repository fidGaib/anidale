package ru.anidale.app

import com.apollographql.apollo.ApolloClient
import com.apollographql.apollo.api.ApolloResponse
import com.apollographql.apollo.api.Operation
import com.apollographql.apollo.network.http.HttpEngine

/** Адрес сайта: API, файлы и сокет — там же. */
const val SITE_URL = "https://anidale.ru"

/**
 * HTTP для Apollo на каждой платформе: на Android — OkHttp с сохраняемыми cookie (в них сессия),
 * на iOS — системный NSURLSession, который хранит cookie сам.
 */
expect fun platformHttpEngine(): HttpEngine

val apollo: ApolloClient by lazy {
    ApolloClient.Builder()
        .serverUrl("$SITE_URL/graphql")
        .httpEngine(platformHttpEngine())
        .build()
}

/** Текст ошибки для человека: сообщение сервера, иначе — про сеть. */
fun <D : Operation.Data> ApolloResponse<D>.errorText(): String? = when {
    exception != null -> "Нет связи с сервером. Проверьте интернет."
    !errors.isNullOrEmpty() -> errors!!.first().message
    else -> null
}
