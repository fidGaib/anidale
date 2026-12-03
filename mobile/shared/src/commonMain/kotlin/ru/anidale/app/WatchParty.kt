package ru.anidale.app

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonObject
import ru.anidale.app.graphql.fragment.WatchPartyFields

/**
 * Управление плеером снаружи (совместный просмотр): команды «перемотай» и «играй/пауза» — в плеер,
 * а действия самого зрителя (пауза, перемотка) — наружу, чтобы отправить их в комнату.
 */
class PlayerControl {
    sealed interface Command {
        data class Seek(val seconds: Double) : Command
        data class Play(val playing: Boolean) : Command
    }

    private val _commands = MutableSharedFlow<Command>(extraBufferCapacity = 16, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val commands: SharedFlow<Command> = _commands.asSharedFlow()

    private val _userActions = MutableSharedFlow<Unit>(extraBufferCapacity = 8, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    /** Зритель сам поставил паузу, продолжил или перемотал. */
    val userActions: SharedFlow<Unit> = _userActions.asSharedFlow()

    /** Позиция и состояние, которые сообщает плеер. */
    var position by mutableDoubleStateOf(0.0)
    var playing by mutableStateOf(false)

    fun seek(seconds: Double) { _commands.tryEmit(Command.Seek(seconds)) }
    fun play(playing: Boolean) { _commands.tryEmit(Command.Play(playing)) }
    fun userAction() { _userActions.tryEmit(Unit) }
}

/** Комната совместного просмотра. */
data class Party(
    val code: String,
    val hostId: Int,
    val hostLogin: String,
    val releaseId: Int,
    val episodeId: Int,
    val position: Double,
    val paused: Boolean,
    val updatedAt: Long,
    val members: List<Peer>,
)

fun WatchPartyFields.toParty() = Party(
    code, host.ownerFields.id ?: 0, host.ownerFields.login.orEmpty(), releaseId, episodeId, position, paused, updatedAt,
    members.map { it.ownerFields.toPeer() },
)

/** Событие сокета watchParty: {party, by, action: sync|join|leave|close}. */
fun parseWsParty(data: JsonElement): Pair<Party, String>? = runCatching {
    val o = data.jsonObject
    val p = o["party"]?.jsonObject ?: return null
    fun str(e: JsonObject?, k: String) = (e?.get(k) as? JsonPrimitive)?.content.orEmpty()
    val host = p["host"] as? JsonObject
    val members = (p["members"] as? JsonArray).orEmpty().mapNotNull { m ->
        val mo = m as? JsonObject ?: return@mapNotNull null
        Peer(str(mo, "id").toIntOrNull() ?: 0, str(mo, "login"), str(mo, "avatar"))
    }
    Party(
        code = str(p, "code"),
        hostId = str(host, "id").toIntOrNull() ?: 0,
        hostLogin = str(host, "login"),
        releaseId = str(p, "releaseId").toIntOrNull() ?: 0,
        episodeId = str(p, "episodeId").toIntOrNull() ?: 0,
        position = (p["position"] as? JsonPrimitive)?.doubleOrNull ?: 0.0,
        paused = str(p, "paused") == "true",
        updatedAt = p.millisField("updatedAt") ?: 0,
        members = members,
    ) to str(o, "action")
}.getOrNull()

/** Панель «Смотреть вместе» под плеером. */
@Composable
fun WatchPartyPanel(
    party: Party?,
    myId: Int,
    inviteLink: String,
    busy: Boolean,
    onCreate: () -> Unit,
    onJoin: (String) -> Unit,
    onLeave: () -> Unit,
) {
    var joining by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var copied by remember { mutableStateOf(false) }
    @Suppress("DEPRECATION")
    val clipboard = LocalClipboardManager.current
    Surface(shape = RoundedCornerShape(12.dp), color = MaterialTheme.colorScheme.surfaceVariant, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Смотреть вместе", fontWeight = FontWeight.Bold)
            if (party == null) {
                Text("Пауза, перемотка и смена серии синхронно у всех в комнате.", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (joining) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(code, { code = it.trim().take(8) }, placeholder = { Text("Код комнаты") }, singleLine = true, modifier = Modifier.weight(1f))
                        TextButton(onClick = { onJoin(code) }, enabled = code.length >= 4 && !busy) { Text("Войти") }
                    }
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = onCreate, enabled = !busy) { Text("Создать комнату") }
                        OutlinedButton(onClick = { joining = true }) { Text("По коду") }
                    }
                }
            } else {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    party.members.take(8).forEach { m ->
                        Box {
                            Avatar(m.avatar, 32.dp)
                            if (m.id == party.hostId) Text("★", fontSize = 10.sp, modifier = Modifier.align(Alignment.BottomEnd))
                        }
                    }
                    Spacer(Modifier.weight(1f))
                    Text(party.code, fontWeight = FontWeight.Bold, fontSize = 16.sp)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { clipboard.setText(AnnotatedString(inviteLink)); copied = true }) {
                        Text(if (copied) "Ссылка скопирована" else "Пригласить")
                    }
                    TextButton(onClick = onLeave) { Text(if (party.hostId == myId) "Закрыть комнату" else "Выйти", color = MaterialTheme.colorScheme.error) }
                }
            }
        }
    }
}
