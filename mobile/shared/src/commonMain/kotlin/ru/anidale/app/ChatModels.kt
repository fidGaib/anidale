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
    /** Реакции: кто и каким эмодзи. */
    val reactions: List<Reaction> = emptyList(),
    /** id сообщения, на которое это ответ (для перехода к нему). */
    val replyToId: Int? = null,
)

data class Reaction(val userId: Int, val emoji: String)

/** Реакции для показа под сообщением: эмодзи, сколько раз и есть ли среди них моя. */
data class ReactionGroup(val emoji: String, val count: Int, val mine: Boolean)

fun List<Reaction>.grouped(myId: Int): List<ReactionGroup> =
    groupBy { it.emoji }.map { (emoji, list) -> ReactionGroup(emoji, list.size, list.any { it.userId == myId }) }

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
    reactions = reactions.map { Reaction(it.userId, it.emoji) },
    replyToId = replyToId,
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
private data class WsReaction(val userId: Int = 0, val emoji: String = "")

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
    val replyToId: Int? = null,
    val replyTo: WsReply? = null,
    val attachments: List<WsAttachment>? = null,
    val reactions: List<WsReaction>? = null,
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
        reactions = m.reactions.orEmpty().map { Reaction(it.userId, it.emoji) },
        replyToId = m.replyToId,
    )
}.getOrNull()

/** Реакции из события messageReactions ({"id": ..., "reactions": [...]}). */
fun parseWsReactions(data: JsonElement): List<Reaction>? = runCatching {
    json.decodeFromJsonElement<List<WsReaction>>(data.jsonObject["reactions"] ?: return null)
        .map { Reaction(it.userId, it.emoji) }
}.getOrNull()

/** Список чисел из события (например, ids в messagesDeleted). */
fun JsonElement.intList(name: String): List<Int> = runCatching {
    json.decodeFromJsonElement<List<Int>>(jsonObject[name] ?: return emptyList())
}.getOrDefault(emptyList())

/** Число из события (например, upTo в messagesRead). */
fun JsonElement.intField(name: String): Int? = (jsonObject[name] as? JsonPrimitive)?.content?.toIntOrNull()

/** Да/нет из события (например, online в presence). */
fun JsonElement.boolField(name: String): Boolean? = (jsonObject[name] as? JsonPrimitive)?.content?.toBooleanStrictOrNull()

/** Время из события: строка ISO или миллисекунды; null — нет или не разобрать. */
fun JsonElement.millisField(name: String): Long? = runCatching {
    val v = jsonObject[name] ?: return null
    if (v is kotlinx.serialization.json.JsonNull) null else v.toMillis()
}.getOrNull()
