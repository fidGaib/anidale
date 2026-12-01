package ru.anidale.app

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.delay
import ru.anidale.app.graphql.ConversationsQuery
import ru.anidale.app.graphql.SearchUsersQuery

/** Сколько получателей за раз принимает сервер (forwardMessage). */
private const val MAX_FORWARD = 10

/**
 * Кому переслать: сначала свои диалоги, при вводе имени — поиск по всем. Можно выбрать до 10 человек.
 * onSend получает их id; sending — пока идёт пересылка.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ForwardSheet(myId: Int, sending: Boolean, onDismiss: () -> Unit, onSend: (List<Int>) -> Unit) {
    var query by remember { mutableStateOf("") }
    var recent by remember { mutableStateOf<List<Peer>>(emptyList()) }
    var found by remember { mutableStateOf<List<Peer>?>(null) }
    var loading by remember { mutableStateOf(true) }
    val chosen = remember { mutableStateListOf<Peer>() }

    LaunchedEffect(Unit) {
        val list = apollo.query(ConversationsQuery()).execute().data?.getConversations.orEmpty()
        recent = list.mapNotNull { c -> c.user.id?.let { Peer(it, c.user.login ?: "", c.user.avatar ?: "") } }
        loading = false
    }
    LaunchedEffect(query) {
        val q = query.trim()
        if (q.isEmpty()) {
            found = null
            return@LaunchedEffect
        }
        delay(400)
        val users = apollo.query(SearchUsersQuery(Optional.present(q), Optional.present(30))).execute().data?.getUsers
        found = users?.filter { it.id != myId && !it.isDeleted }?.map { Peer(it.id, it.login, it.avatar) }.orEmpty()
    }

    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.navigationBarsPadding()) {
            Text("Переслать", fontWeight = FontWeight.Bold, fontSize = 18.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 4.dp))
            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text("Найти человека") },
                singleLine = true,
                shape = RoundedCornerShape(24.dp),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
            )
            val people = found ?: recent
            Box(Modifier.fillMaxWidth().heightIn(min = 120.dp, max = 420.dp)) {
                when {
                    loading -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                    people.isEmpty() -> Text(
                        if (found != null) "Никого не нашлось" else "Диалогов пока нет — найдите человека по имени",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.align(Alignment.Center).padding(24.dp),
                    )
                    else -> LazyColumn {
                        items(people, key = { it.id }) { p ->
                            val checked = chosen.any { it.id == p.id }
                            Row(
                                Modifier.fillMaxWidth().clickable(enabled = checked || chosen.size < MAX_FORWARD) {
                                    if (checked) chosen.removeAll { it.id == p.id } else chosen.add(p)
                                }.padding(horizontal = 16.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Avatar(p.avatar, 42.dp)
                                Text(p.login, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                                Checkbox(checked = checked, onCheckedChange = null)
                            }
                        }
                    }
                }
            }
            Button(
                onClick = { onSend(chosen.map { it.id }) },
                enabled = chosen.isNotEmpty() && !sending,
                modifier = Modifier.fillMaxWidth().padding(16.dp),
            ) {
                if (sending) CircularProgressIndicator(Modifier.padding(2.dp), strokeWidth = 2.dp)
                else Text(if (chosen.isEmpty()) "Выберите, кому" else "Переслать (${chosen.size})")
            }
        }
    }
}
