package ru.anidale.app

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import ru.anidale.app.graphql.fragment.MessageFields
import kotlin.time.Instant

data class ChatAttachment(
    val id: Int,
    val kind: String,
    val name: String,
    val size: Int,
    val file: String,
    val thumb: String,
    val width: Int,
    val height: Int,
)

data class ChatMessage(
    val id: Int,
    val text: String,
    /** Время отправки, миллисекунды. */
    val date: Long,
    val senderId: Int,
    val recipientId: Int,
    val edited: Boolean,
    val forwardedFrom: String?,
    /** Краткое содержимое сообщения, на которое это ответ. */
    val replyText: String?,
    val attachments: List<ChatAttachment>,
)

/** Что показать вместо текста: «Фото», «Видео», «Аудио» или имя файла. */
fun ChatMessage.label(): String {
    if (text.isNotBlank()) return text
    val first = attachments.firstOrNull() ?: return ""
    val kind = kindLabel(first.kind) ?: first.name
    return if (attachments.size > 1) "$kind и ещё ${attachments.size - 1}" else kind
}

private fun kindLabel(kind: String?): String? = when (kind) {
    "image" -> "Фото"
    "video" -> "Видео"
    "audio" -> "Аудио"
    else -> null
}

fun MessageFields.toChat() = ChatMessage(
    id = id,
    text = text,
    date = date,
    senderId = senderId,
    recipientId = recipientId,
    edited = editedAt != null,
    forwardedFrom = forwardedFrom,
    replyText = replyTo?.let { it.text.ifBlank { kindLabel(it.attachmentKind) ?: it.attachmentName ?: "Вложение" } },
    attachments = attachments.map { ChatAttachment(it.id, it.kind, it.name, it.size, it.file, it.thumb, it.width, it.height) },
)

// ---------- Сообщение из WebSocket ----------
// Сервер шлёт там JSON модели напрямую: дата — строкой ISO, а не числом, как в GraphQL.

@Serializable
private data class WsAttachment(
    val id: Int = 0,
    val kind: String = "file",
    val name: String = "",
    val size: Int = 0,
    val file: String = "",
    val thumb: String = "",
    val width: Int = 0,
    val height: Int = 0,
)

@Serializable
private data class WsReply(
    val text: String = "",
    val attachmentKind: String? = null,
    val attachmentName: String? = null,
)

@Serializable
private data class WsMessage(
    val id: Int,
    val text: String = "",
    val date: JsonElement,
    val senderId: Int,
    val recipientId: Int,
    val editedAt: JsonElement? = null,
    val forwardedFrom: String? = null,
    val replyTo: WsReply? = null,
    val attachments: List<WsAttachment>? = null,
)

private val json = Json { ignoreUnknownKeys = true }

private fun JsonElement.toMillis(): Long {
    val p = jsonPrimitive
    return p.longOrNull ?: Instant.parse(p.content).toEpochMilliseconds()
}

/** Сообщение из события newMessage / messageUpdated ({"message": {...}}); null — не разобрать. */
fun parseWsMessage(data: JsonElement): ChatMessage? = runCatching {
    val m = json.decodeFromJsonElement<WsMessage>(data.jsonObject["message"] ?: data)
    ChatMessage(
        id = m.id,
        text = m.text,
        date = m.date.toMillis(),
        senderId = m.senderId,
        recipientId = m.recipientId,
        edited = m.editedAt != null && m.editedAt !is kotlinx.serialization.json.JsonNull,
        forwardedFrom = m.forwardedFrom,
        replyText = m.replyTo?.let { it.text.ifBlank { kindLabel(it.attachmentKind) ?: it.attachmentName ?: "Вложение" } },
        attachments = m.attachments.orEmpty().map {
            ChatAttachment(it.id, it.kind, it.name, it.size, it.file, it.thumb, it.width, it.height)
        },
    )
}.getOrNull()

/** Число из события (например, upTo в messagesRead). */
fun JsonElement.intField(name: String): Int? = (jsonObject[name] as? JsonPrimitive)?.content?.toIntOrNull()
