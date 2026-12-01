package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.CreatePostMutation
import ru.anidale.app.graphql.type.CreatePost
import ru.anidale.app.graphql.type.PollInput

/** Новая запись на своей странице: текст, фото и видео, опрос. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CreatePostScreen(
    me: Me,
    onBack: () -> Unit,
    onPublished: (FeedPost) -> Unit,
    /** Запись на стену сообщества: от администратора — сразу, от участника — в предложку. */
    communityId: Int? = null,
    title: String = "Новая запись",
    action: String = "Опубликовать",
) {
    var text by remember { mutableStateOf("") }
    val media = remember { mutableStateListOf<PickedMedia>() }
    val pick = rememberMediaPicker { picked ->
        media.addAll(picked.filter { p -> media.none { it.key == p.key } }.take(MAX_ATTACHMENTS - media.size))
    }
    var withPoll by remember { mutableStateOf(false) }
    var question by remember { mutableStateOf("") }
    val options = remember { mutableStateListOf("", "") }
    var multiple by remember { mutableStateOf(false) }
    var anonymous by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    val pollReady = !withPoll || (question.isNotBlank() && options.count { it.isNotBlank() } >= 2)
    val canPublish = !busy && pollReady && (text.isNotBlank() || media.isNotEmpty() || withPoll)

    fun publish() {
        busy = true
        error = null
        scope.launch {
            val photos = media.filter { !it.isVideo }.map { it.upload }
            val videos = media.filter { it.isVideo }.map { it.upload }
            val input = CreatePost(
                owner = me.id,
                communityId = Optional.presentIfNotNull(communityId),
                description = Optional.presentIfNotNull(text.trim().ifBlank { null }),
                images = if (photos.isEmpty()) Optional.Absent else Optional.present(photos),
                videos = if (videos.isEmpty()) Optional.Absent else Optional.present(videos),
                poll = if (!withPoll) Optional.Absent else Optional.present(
                    PollInput(
                        question = question.trim(),
                        options = options.map { it.trim() }.filter { it.isNotEmpty() },
                        anonymous = Optional.present(anonymous),
                        multiple = Optional.present(multiple),
                    ),
                ),
            )
            val r = apollo.mutation(CreatePostMutation(input)).execute()
            val post = r.data?.createPost?.postFields?.toModel()
            busy = false
            if (post != null) onPublished(post) else error = r.errorText() ?: "Не опубликовалось"
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack, enabled = !busy) { Text("←", fontSize = 22.sp) } },
                title = { Text(title, fontWeight = FontWeight.Bold) },
                actions = {
                    TextButton(onClick = ::publish, enabled = canPublish) {
                        if (busy) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) else Text(action)
                    }
                },
            )
        },
    ) { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            OutlinedTextField(
                value = text,
                onValueChange = { text = it },
                placeholder = { Text("Что нового?") },
                modifier = Modifier.fillMaxWidth().heightIn(min = 140.dp),
                enabled = !busy,
            )
            if (media.isNotEmpty()) {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(vertical = 2.dp)) {
                    items(media, key = { it.key }) { f ->
                        Box(Modifier.size(84.dp).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
                            if (f.isVideo) {
                                Box(Modifier.fillMaxSize().background(Color(0xFF1B1B1B)), contentAlignment = Alignment.Center) { Text("▶", color = Color.White, fontSize = 22.sp) }
                            } else {
                                AsyncImage(model = f.preview, contentDescription = f.name, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
                            }
                            if (!busy) {
                                Box(
                                    Modifier.align(Alignment.TopEnd).padding(3.dp).size(22.dp).clip(CircleShape)
                                        .background(Color.Black.copy(alpha = 0.6f)).clickable { media.remove(f) },
                                    contentAlignment = Alignment.Center,
                                ) { Text("✕", color = Color.White, fontSize = 12.sp) }
                            }
                        }
                    }
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = pick, enabled = !busy && media.size < MAX_ATTACHMENTS) { Text("＋ Фото или видео") }
                OutlinedButton(onClick = { withPoll = !withPoll }, enabled = !busy) { Text(if (withPoll) "Убрать опрос" else "＋ Опрос") }
            }
            if (withPoll) {
                Column(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant).padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(value = question, onValueChange = { question = it }, placeholder = { Text("Вопрос") }, modifier = Modifier.fillMaxWidth())
                    options.forEachIndexed { i, o ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            OutlinedTextField(
                                value = o,
                                onValueChange = { options[i] = it },
                                placeholder = { Text("Вариант ${i + 1}") },
                                singleLine = true,
                                modifier = Modifier.weight(1f),
                            )
                            if (options.size > 2) IconButton(onClick = { options.removeAt(i) }) { Text("✕") }
                        }
                    }
                    if (options.size < 10) TextButton(onClick = { options.add("") }) { Text("＋ Ещё вариант") }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = multiple, onCheckedChange = { multiple = it })
                        Text("Несколько ответов")
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = anonymous, onCheckedChange = { anonymous = it })
                        Text("Анонимный")
                    }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (busy && media.any { it.isVideo }) {
                Text("Видео загружается, это может занять время…", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 13.sp)
            }
            Button(onClick = ::publish, enabled = canPublish, modifier = Modifier.fillMaxWidth()) { Text("Опубликовать") }
        }
    }
}
