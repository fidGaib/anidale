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
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.layout.navigationBarsPadding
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
    /** С чего начать: poll — сразу с опросом, photo/clip — сразу выбор фото или видео. */
    start: String = "",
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
    // Вложения из своего: треки «моей музыки» и свои видео (к записи прикрепляются копии)
    val tracks = remember { mutableStateListOf<Track>() }
    val myVideos = remember { mutableStateListOf<Pair<Int, String>>() }
    var uncompressed by remember { mutableStateOf(false) }
    // Вид картинок, как на сайте: при двух и больше — сетка по умолчанию или слайдер
    var imageLayout by remember { mutableStateOf("grid") }
    val audio = remember { mutableStateListOf<PickedMedia>() }
    val pickAudio = rememberFilePicker("audio/*") { picked -> audio.addAll(picked.filter { p -> p.mime.startsWith("audio/") && audio.none { it.key == p.key } }) }
    var pickTracks by remember { mutableStateOf(false) }
    var pickVideos by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(start) {
        when (start) {
            "poll" -> withPoll = true
            "photo", "clip" -> pick()
        }
    }

    val pollReady = !withPoll || (question.isNotBlank() && options.count { it.isNotBlank() } >= 2)
    val canPublish = !busy && pollReady && (text.isNotBlank() || media.isNotEmpty() || withPoll || tracks.isNotEmpty() || myVideos.isNotEmpty() || audio.isNotEmpty())

    fun publish() {
        busy = true
        error = null
        scope.launch {
            val photos = media.filter { !it.isVideo }.map { it.upload }
            val videos = media.filter { it.isVideo }.map { it.upload }
            val input = CreatePost(
                owner = me.id,
                communityId = Optional.presentIfNotNull(communityId),
                uncompressed = if (uncompressed && photos.isNotEmpty()) Optional.present(true) else Optional.Absent,
                musicIds = if (tracks.isEmpty()) Optional.Absent else Optional.present(tracks.map { it.id }),
                music = if (audio.isEmpty()) Optional.Absent else Optional.present(audio.map { it.upload }),
                videoIds = if (myVideos.isEmpty()) Optional.Absent else Optional.present(myVideos.map { it.first }),
                description = Optional.presentIfNotNull(text.trim().ifBlank { null }),
                images = if (photos.isEmpty()) Optional.Absent else Optional.present(photos),
                imageLayout = if (photos.size > 1) Optional.present(imageLayout) else Optional.Absent,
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
                navigationIcon = { IconButton(onClick = onBack, enabled = !busy) { BackArrow() } },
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
            SiteField(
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
                                Box(Modifier.fillMaxSize().background(Color(0xFF1B1B1B)), contentAlignment = Alignment.Center) { LineIcon(LineIcons.Play, 22.dp, tint = Color.White) }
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
            MentionSuggestions(text, { text = it })
            tracks.forEach { t ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TrackCover(t, 36.dp)
                    Text(t.label.ifBlank { "Без названия" }, modifier = Modifier.weight(1f).padding(start = 8.dp), maxLines = 1)
                    if (!busy) IconButton(onClick = { tracks.remove(t) }) { LineIcon(LineIcons.Close, 20.dp) }
                }
            }
            audio.forEach { a ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("🎵  " + a.name, modifier = Modifier.weight(1f), maxLines = 1)
                    if (!busy) IconButton(onClick = { audio.remove(a) }) { LineIcon(LineIcons.Close, 20.dp) }
                }
            }
            myVideos.forEach { v ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(v.second.ifBlank { "Видео" }, modifier = Modifier.weight(1f), maxLines = 1)
                    if (!busy) IconButton(onClick = { myVideos.remove(v) }) { LineIcon(LineIcons.Close, 20.dp) }
                }
            }
            // Вложения — иконками сайта: фото и видео, опрос, своя музыка, загрузка аудио, свои видео
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                AttachButton(enabled = !busy && media.size < MAX_ATTACHMENTS, onClick = pick) { SiteIcon("add_photo", 26.dp, muted = busy) }
                AttachButton(enabled = !busy, active = withPoll, onClick = { withPoll = !withPoll }) {
                    LineIcon(LineIcons.Poll, 24.dp, tint = MaterialTheme.colorScheme.primary)
                }
                AttachButton(enabled = !busy, active = tracks.isNotEmpty(), onClick = { pickTracks = true }) { SiteIcon("music", 26.dp, muted = busy) }
                AttachButton(enabled = !busy, active = audio.isNotEmpty(), onClick = pickAudio) {
                    LineIcon(LineIcons.Upload, 24.dp, tint = MaterialTheme.colorScheme.primary)
                }
                AttachButton(enabled = !busy, active = myVideos.isNotEmpty(), onClick = { pickVideos = true }) { SiteIcon("video", 26.dp, muted = busy) }
            }
            if (media.count { !it.isVideo } > 1) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Вид картинок", fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    listOf(Triple("grid", "Сетка", LineIcons.Grid), Triple("slider", "Слайдер", LineIcons.Slider)).forEach { (value, label, icon) ->
                        val active = imageLayout == value
                        Row(
                            Modifier.clip(RoundedCornerShape(16.dp))
                                .background(if (active) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surfaceContainerLowest)
                                .clickable(enabled = !busy) { imageLayout = value }.padding(horizontal = 12.dp, vertical = 7.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            val tint = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant
                            LineIcon(icon, 16.dp, tint = tint)
                            Text(label, fontSize = 14.sp, color = tint)
                        }
                    }
                }
            }
            if (media.any { !it.isVideo }) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = uncompressed, onCheckedChange = { uncompressed = it })
                    Text("Фото без сжатия (оригинал откроется по нажатию)", fontSize = 14.sp)
                }
            }
            if (pickTracks) MyTracksSheet(me.id, chosen = tracks.map { it.id }.toSet(), onClose = { pickTracks = false }) { t ->
                if (tracks.none { it.id == t.id }) tracks.add(t) else tracks.removeAll { it.id == t.id }
            }
            if (pickVideos) MyVideosSheet(me.id, chosen = myVideos.map { it.first }.toSet(), onClose = { pickVideos = false }) { id, title ->
                if (myVideos.none { it.first == id }) myVideos.add(id to title) else myVideos.removeAll { it.first == id }
            }
            if (withPoll) {
                Column(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant).padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SiteField(value = question, onValueChange = { question = it }, placeholder = { Text("Вопрос") }, modifier = Modifier.fillMaxWidth())
                    options.forEachIndexed { i, o ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            SiteField(
                                value = o,
                                onValueChange = { options[i] = it },
                                placeholder = { Text("Вариант ${i + 1}") },
                                singleLine = true,
                                modifier = Modifier.weight(1f),
                            )
                            if (options.size > 2) IconButton(onClick = { options.removeAt(i) }) { LineIcon(LineIcons.Close, 20.dp) }
                        }
                    }
                    if (options.size < 10) TextButton(onClick = { options.add("") }) { Text("Ещё вариант") }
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


/** Выбор треков из своей музыки для записи. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MyTracksSheet(meId: Int, chosen: Set<Int>, onClose: () -> Unit, onToggle: (Track) -> Unit) {
    var list by remember { mutableStateOf<List<Track>?>(null) }
    LaunchedEffect(meId) {
        list = apollo.query(ru.anidale.app.graphql.MyMusicQuery(meId, 200, 1)).execute().data?.getMusic
            ?.map { m -> m.trackFields.let { Track(it.id ?: 0, it.title.orEmpty(), it.artist.orEmpty(), it.file.orEmpty()) } } ?: emptyList()
    }
    androidx.compose.material3.ModalBottomSheet(onDismissRequest = onClose) {
        Text("Из моей музыки", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
        val l = list
        when {
            l == null -> Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            l.isEmpty() -> Text("В вашей музыке пока нет треков", modifier = Modifier.padding(24.dp))
            else -> androidx.compose.foundation.lazy.LazyColumn(Modifier.heightIn(max = 480.dp)) {
                items(l, key = { it.id }) { t ->
                    Row(Modifier.fillMaxWidth().clickable { onToggle(t) }.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = t.id in chosen, onCheckedChange = { onToggle(t) })
                        Text(t.label.ifBlank { "Без названия" }, maxLines = 1)
                    }
                }
            }
        }
        TextButton(onClick = onClose, modifier = Modifier.align(Alignment.End).padding(end = 16.dp).navigationBarsPadding()) { Text("Готово") }
    }
}

/** Выбор своих видео для записи. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MyVideosSheet(meId: Int, chosen: Set<Int>, onClose: () -> Unit, onToggle: (Int, String) -> Unit) {
    var list by remember { mutableStateOf<List<Pair<Int, String>>?>(null) }
    LaunchedEffect(meId) {
        list = apollo.query(ru.anidale.app.graphql.VideosQuery(meId, Optional.present(100), Optional.present(0))).execute().data?.getVideos
            ?.map { it.userVideoFields.id to it.userVideoFields.title } ?: emptyList()
    }
    androidx.compose.material3.ModalBottomSheet(onDismissRequest = onClose) {
        Text("Из моих видео", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
        val l = list
        when {
            l == null -> Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            l.isEmpty() -> Text("У вас пока нет видео", modifier = Modifier.padding(24.dp))
            else -> androidx.compose.foundation.lazy.LazyColumn(Modifier.heightIn(max = 480.dp)) {
                items(l, key = { it.first }) { (id, title) ->
                    Row(Modifier.fillMaxWidth().clickable { onToggle(id, title) }.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = id in chosen, onCheckedChange = { onToggle(id, title) })
                        Text(title.ifBlank { "Видео" }, maxLines = 1)
                    }
                }
            }
        }
        TextButton(onClick = onClose, modifier = Modifier.align(Alignment.End).padding(end = 16.dp).navigationBarsPadding()) { Text("Готово") }
    }
}


/** Круглая кнопка-иконка вложения; active — подсвечена (опрос включён, что-то выбрано). */
@Composable
private fun AttachButton(enabled: Boolean, active: Boolean = false, onClick: () -> Unit, icon: @Composable () -> Unit) {
    Box(
        Modifier.size(46.dp).clip(CircleShape).pressable(enabled = enabled, onClick = onClick)
            .background(if (active) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainerLowest),
        contentAlignment = Alignment.Center,
    ) { icon() }
}
