package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChangedBy
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import ru.anidale.app.graphql.AddMusicMutation
import ru.anidale.app.graphql.AllMusicQuery
import ru.anidale.app.graphql.MyMusicQuery
import ru.anidale.app.graphql.RemoveMyMusicMutation
import ru.anidale.app.graphql.UploadMusicMutation
import ru.anidale.app.graphql.fragment.TrackFields
import kotlin.time.Clock

@Serializable
data class Playlist(val id: Long, val title: String, val tracks: List<Track> = emptyList())

private fun TrackFields.toTrack() = Track(id ?: 0, title.orEmpty(), artist.orEmpty(), file.orEmpty())

private val json = Json { ignoreUnknownKeys = true }

private const val MUSIC_PAGE = 100

/** Разделы как на сайте; плейлист — отдельный экран внутри раздела «Плейлисты». */
enum class MusicSection(val title: String) {
    My("Моя музыка"),
    Wave("Волна"),
    Liked("Мне нравится"),
    Recent("Недавние"),
    Playlists("Плейлисты"),
}

data class MusicState(
    val my: List<Track> = emptyList(),
    val catalog: List<Track> = emptyList(),
    val wave: List<Track> = emptyList(),
    val liked: List<Track> = emptyList(),
    val recent: List<Track> = emptyList(),
    val playlists: List<Playlist> = emptyList(),
    val loading: Boolean = true,
    val error: String? = null,
    val notice: String? = null,
    val uploading: String? = null,
) {
    val myFiles: Set<String> get() = my.map { it.file }.toSet()
    fun isLiked(t: Track) = liked.any { it.file == t.file }
}

/** Без повторов по файлу: одни и те же записи бывают и в каталоге, и в «моей музыке». */
private fun List<Track>.dedupe(): List<Track> {
    val seen = HashSet<String>()
    return filter { it.file.isNotBlank() && seen.add(it.file) }
}

private fun List<Track>.upsertFront(t: Track, limit: Int? = null): List<Track> {
    val r = listOf(t) + filter { it.file != t.file }
    return if (limit != null) r.take(limit) else r
}

class MusicViewModel(private val meId: Int) : ViewModel() {
    private val _state = MutableStateFlow(MusicState())
    val state: StateFlow<MusicState> = _state.asStateFlow()

    init {
        // Плейлисты, «мне нравится» и недавние живут на устройстве — как на сайте в браузере
        _state.update {
            it.copy(
                liked = read("music.liked.$meId") ?: emptyList(),
                recent = read("music.recent.$meId") ?: emptyList(),
                playlists = read("music.playlists.$meId") ?: emptyList(),
            )
        }
        load()
        // Что заиграло — в «Недавние»
        viewModelScope.launch {
            MusicPlayer.state.distinctUntilChangedBy { it.current?.file }.collect { p ->
                p.current?.let { t -> _state.update { s -> s.copy(recent = s.recent.upsertFront(t, 50)) }; save() }
            }
        }
    }

    private inline fun <reified T> read(key: String): T? =
        prefGet(key)?.let { runCatching { json.decodeFromString<T>(it) }.getOrNull() }

    private fun save() {
        val s = _state.value
        prefSet("music.liked.$meId", json.encodeToString(s.liked))
        prefSet("music.recent.$meId", json.encodeToString(s.recent))
        prefSet("music.playlists.$meId", json.encodeToString(s.playlists))
    }

    fun load() {
        viewModelScope.launch {
            val my = pages { page -> apollo.query(MyMusicQuery(meId, MUSIC_PAGE, page)).execute().let { r -> r.data?.getMusic?.map { it.trackFields.toTrack() } to r.errorText() } }
            val all = pages { page -> apollo.query(AllMusicQuery(MUSIC_PAGE, page)).execute().let { r -> r.data?.getAllMusic?.map { it.trackFields.toTrack() } to r.errorText() } }
            _state.update {
                val catalog = (all.first ?: emptyList()).dedupe()
                it.copy(
                    loading = false,
                    my = (my.first ?: emptyList()).dedupe(),
                    catalog = catalog,
                    wave = catalog.shuffled(),
                    error = if (my.first == null) my.second else null,
                )
            }
        }
    }

    /** Все страницы подряд (до 10): сервер отдаёт по 100 треков. */
    private suspend fun pages(fetch: suspend (Int) -> Pair<List<Track>?, String?>): Pair<List<Track>?, String?> {
        val out = mutableListOf<Track>()
        for (page in 1..10) {
            val (list, err) = fetch(page)
            if (list == null) return (if (page == 1) null else out) to err
            out += list
            if (list.size < MUSIC_PAGE) break
        }
        return out to null
    }

    fun shuffleWave() = _state.update { it.copy(wave = it.catalog.shuffled()) }

    fun toggleLike(t: Track) {
        _state.update { s -> s.copy(liked = if (s.isLiked(t)) s.liked.filter { it.file != t.file } else s.liked.upsertFront(t)) }
        save()
    }

    fun upload(files: List<PickedMedia>) {
        viewModelScope.launch {
            val errors = mutableListOf<String>()
            var added = 0
            files.forEachIndexed { i, f ->
                if (!f.mime.startsWith("audio/")) {
                    errors += "«${f.name}» — это не аудио"
                    return@forEachIndexed
                }
                _state.update { it.copy(uploading = "Загрузка ${i + 1} из ${files.size}: ${f.name}") }
                val title = f.name.substringBeforeLast('.').ifBlank { f.name }
                val r = apollo.mutation(UploadMusicMutation(title, com.apollographql.apollo.api.Optional.Absent, f.upload)).execute()
                val t = r.data?.createMusic?.trackFields?.toTrack()
                if (t != null) {
                    added++
                    _state.update { s -> s.copy(my = s.my.upsertFront(t), catalog = s.catalog.upsertFront(t)) }
                } else {
                    errors += "«${f.name}»: ${r.errorText() ?: "не загрузилось"}"
                }
            }
            _state.update {
                it.copy(
                    uploading = null,
                    error = errors.joinToString(". ").ifBlank { null },
                    notice = when (added) {
                        0 -> null
                        1 -> "Трек загружен"
                        else -> "Загружено треков: $added"
                    },
                )
            }
        }
    }

    fun addToMine(t: Track) {
        viewModelScope.launch {
            val r = apollo.mutation(AddMusicMutation(t.id)).execute()
            val added = r.data?.addMusic?.trackFields?.toTrack()
            if (added != null) _state.update { s -> s.copy(my = s.my.upsertFront(added), notice = "Добавлено в вашу музыку") }
            else _state.update { it.copy(error = r.errorText() ?: "Не получилось") }
        }
    }

    fun removeFromMine(t: Track) {
        viewModelScope.launch {
            val r = apollo.mutation(RemoveMyMusicMutation(t.file)).execute()
            if (r.data?.removeMyMusic == true) _state.update { s -> s.copy(my = s.my.filter { it.file != t.file }, notice = "Убрано из вашей музыки") }
            else _state.update { it.copy(error = r.errorText() ?: "Не получилось") }
        }
    }

    fun createPlaylist(title: String): Long? {
        val name = title.trim().ifBlank { return null }
        val id = Clock.System.now().toEpochMilliseconds()
        _state.update { it.copy(playlists = it.playlists + Playlist(id, name)) }
        save()
        return id
    }

    fun renamePlaylist(id: Long, title: String) {
        if (title.isBlank()) return
        _state.update { s -> s.copy(playlists = s.playlists.map { if (it.id == id) it.copy(title = title.trim()) else it }) }
        save()
    }

    fun deletePlaylist(id: Long) {
        _state.update { s -> s.copy(playlists = s.playlists.filter { it.id != id }) }
        save()
    }

    fun addToPlaylist(id: Long, t: Track) {
        _state.update { s ->
            s.copy(
                playlists = s.playlists.map { p -> if (p.id == id && p.tracks.none { it.file == t.file }) p.copy(tracks = p.tracks + t) else p },
                notice = "Добавлено в плейлист",
            )
        }
        save()
    }

    fun removeFromPlaylist(id: Long, t: Track) {
        _state.update { s -> s.copy(playlists = s.playlists.map { p -> if (p.id == id) p.copy(tracks = p.tracks.filter { it.file != t.file }) else p }) }
        save()
    }

    fun messagesShown() = _state.update { it.copy(notice = null, error = null) }
}

/** Цветная «обложка» трека: у треков нет картинок, цвет постоянный для файла. */
private val CoverColors = listOf(
    Color(0xFFB2452F) to Color(0xFFE7925A),
    Color(0xFF6A3D9A) to Color(0xFFC77DFF),
    Color(0xFF1D6F72) to Color(0xFF5CC8B8),
    Color(0xFF2F4FB2) to Color(0xFF7AA2F7),
    Color(0xFF8A5A00) to Color(0xFFF2B84B),
    Color(0xFF8E1B4F) to Color(0xFFF06292),
)

@Composable
fun TrackCover(t: Track?, size: Dp, playing: Boolean = false) {
    val (a, b) = CoverColors[((t?.file?.hashCode() ?: 0) and 0x7fffffff) % CoverColors.size]
    Box(Modifier.size(size).clip(RoundedCornerShape(8.dp)).background(Brush.linearGradient(listOf(a, b))), contentAlignment = Alignment.Center) {
        LineIcon(if (playing) LineIcons.Wave else LineIcons.Note, size * 0.45f, tint = Color.White)
    }
}

// ---------- Экран ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MusicScreen(me: Me, onBack: (() -> Unit)? = null) {
    val vm: MusicViewModel = viewModel(key = "music-${me.id}") { MusicViewModel(me.id) }
    val s by vm.state.collectAsStateWithLifecycle()
    val player by MusicPlayer.state.collectAsStateWithLifecycle()
    var section by rememberSaveable { mutableStateOf(MusicSection.My) }
    var openPlaylist by rememberSaveable { mutableStateOf<Long?>(null) }
    var query by rememberSaveable { mutableStateOf("") }
    var menuFor by remember { mutableStateOf<Track?>(null) }
    var pickPlaylistFor by remember { mutableStateOf<Track?>(null) }
    var createOpen by remember { mutableStateOf(false) }
    var renameFor by remember { mutableStateOf<Playlist?>(null) }
    var deleteFor by remember { mutableStateOf<Playlist?>(null) }
    val snack = remember { SnackbarHostState() }
    val pick = rememberFilePicker("audio/*") { vm.upload(it) }
    LaunchedEffect(s.notice, s.error) {
        (s.error ?: s.notice)?.let { snack.showSnackbar(it); vm.messagesShown() }
    }

    val playlist = s.playlists.firstOrNull { it.id == openPlaylist }
    val search = query.trim().lowercase()
    val tracks: List<Track> = when {
        search.isNotEmpty() -> (s.my + s.catalog).dedupe().filter { it.title.lowercase().contains(search) || it.artist.lowercase().contains(search) }
        playlist != null -> playlist.tracks
        else -> when (section) {
            MusicSection.My -> s.my
            MusicSection.Wave -> s.wave
            MusicSection.Liked -> s.liked
            MusicSection.Recent -> s.recent
            MusicSection.Playlists -> emptyList()
        }
    }

    menuFor?.let { t ->
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            Text(t.label, fontWeight = FontWeight.Bold, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp), maxLines = 2)
            MenuAction(if (s.isLiked(t)) "Убрать из «Мне нравится»" else "Мне нравится") { vm.toggleLike(t); menuFor = null }
            if (t.file !in s.myFiles) MenuAction("Добавить в мою музыку") { vm.addToMine(t); menuFor = null }
            MenuAction("Добавить в плейлист") { pickPlaylistFor = t; menuFor = null }
            if (playlist != null) MenuAction("Убрать из плейлиста") { vm.removeFromPlaylist(playlist.id, t); menuFor = null }
            if (t.file in s.myFiles) MenuAction("Убрать из моей музыки", danger = true) { vm.removeFromMine(t); menuFor = null }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    pickPlaylistFor?.let { t ->
        ModalBottomSheet(onDismissRequest = { pickPlaylistFor = null }) {
            Text("В плейлист", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            s.playlists.forEach { p -> MenuAction("${p.title} · ${p.tracks.size}") { vm.addToPlaylist(p.id, t); pickPlaylistFor = null } }
            MenuAction("Новый плейлист") { createOpen = true }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    if (createOpen) {
        NameDialog("Новый плейлист", "", onDismiss = { createOpen = false }) { name ->
            val id = vm.createPlaylist(name)
            pickPlaylistFor?.let { t -> if (id != null) vm.addToPlaylist(id, t) }
            pickPlaylistFor = null
            createOpen = false
        }
    }
    renameFor?.let { p -> NameDialog("Переименовать", p.title, onDismiss = { renameFor = null }) { vm.renamePlaylist(p.id, it); renameFor = null } }
    deleteFor?.let { p ->
        AlertDialog(
            onDismissRequest = { deleteFor = null },
            title = { Text("Удалить плейлист «${p.title}»?") },
            text = { Text("Треки останутся в вашей музыке.") },
            confirmButton = { TextButton(onClick = { vm.deletePlaylist(p.id); openPlaylist = null; deleteFor = null }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { deleteFor = null }) { Text("Отмена") } },
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = {
                    if (playlist != null && search.isEmpty()) IconButton(onClick = { openPlaylist = null }) { BackArrow() }
                    else if (onBack != null) IconButton(onClick = onBack) { BackArrow() }
                },
                title = { Text(if (playlist != null && search.isEmpty()) playlist.title else "Музыка", fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                actions = { TextButton(onClick = pick, enabled = s.uploading == null) { Text("Загрузить") } },
            )
        },
        snackbarHost = { SnackbarHost(snack) },
    ) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 16.dp)) {
            item {
                SiteField(
                    value = query,
                    onValueChange = { query = it },
                    placeholder = { Text("Поиск по трекам и исполнителям") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    trailingIcon = { if (query.isNotEmpty()) IconButton(onClick = { query = "" }) { LineIcon(LineIcons.Close, 20.dp) } },
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
                )
            }
            s.uploading?.let { u ->
                item {
                    Column(Modifier.padding(horizontal = 16.dp, vertical = 6.dp)) {
                        Text(u, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        LinearProgressIndicator(Modifier.fillMaxWidth().padding(top = 4.dp))
                    }
                }
            }
            if (search.isEmpty() && playlist == null) {
                item {
                    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        MusicSection.entries.forEach { sec ->
                            FilterChip(selected = section == sec, onClick = { section = sec }, label = { Text(sec.title) })
                        }
                    }
                }
            }
            // Шапка списка: название, количество, «Слушать» / «Перемешать»
            if (search.isEmpty() && (section != MusicSection.Playlists || playlist != null)) {
                item {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(tracksWord(tracks.size), color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 13.sp, modifier = Modifier.weight(1f))
                        if (section == MusicSection.Wave && playlist == null) TextButton(onClick = vm::shuffleWave) { Text("Новая волна") }
                        if (tracks.isNotEmpty()) {
                            IconButton(onClick = { MusicPlayer.play(tracks.shuffled(), 0) }) { LineIcon(LineIcons.Shuffle) }
                            Button(onClick = { MusicPlayer.play(tracks, 0) }) { Text("Слушать") }
                        }
                    }
                }
                if (playlist != null) {
                    item {
                        Row(Modifier.padding(horizontal = 8.dp)) {
                            TextButton(onClick = { renameFor = playlist }) { Text("Переименовать") }
                            TextButton(onClick = { deleteFor = playlist }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
                        }
                    }
                }
            }
            if (search.isEmpty() && section == MusicSection.Playlists && playlist == null) {
                item { MenuAction("Создать плейлист") { createOpen = true } }
                if (s.playlists.isEmpty()) item { Hint("Плейлистов пока нет") }
                items(s.playlists, key = { "p" + it.id }) { p ->
                    Row(
                        Modifier.fillMaxWidth().clickable { openPlaylist = p.id }.padding(horizontal = 16.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TrackCover(p.tracks.firstOrNull(), 48.dp)
                        Column(Modifier.padding(start = 12.dp).weight(1f)) {
                            Text(p.title, fontWeight = FontWeight.SemiBold)
                            Text(tracksWord(p.tracks.size), fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            } else {
                when {
                    s.loading && tracks.isEmpty() -> item { Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                    tracks.isEmpty() -> item {
                        Hint(
                            when {
                                search.isNotEmpty() -> "По запросу «$query» ничего не нашлось"
                                playlist != null -> "В плейлисте пока пусто — добавляйте треки через меню ⋯"
                                section == MusicSection.My -> "Здесь пока пусто — загрузите треки или добавьте из волны"
                                section == MusicSection.Liked -> "Отмечайте треки сердечком — они соберутся здесь"
                                section == MusicSection.Recent -> "Здесь появятся треки, которые вы слушали"
                                else -> "В каталоге пока нет треков"
                            },
                        )
                    }
                    else -> items(tracks, key = { "t" + it.file }) { t ->
                        val current = player.current?.file == t.file
                        TrackRow(
                            t,
                            current = current,
                            playing = current && player.playing,
                            liked = s.isLiked(t),
                            mine = t.file in s.myFiles,
                            onPlay = { if (current) MusicPlayer.toggle() else MusicPlayer.play(tracks, tracks.indexOf(t)) },
                            onLike = { vm.toggleLike(t) },
                            onAdd = { vm.addToMine(t) },
                            onMenu = { menuFor = t },
                        )
                    }
                }
            }
        }
    }
}

private fun tracksWord(n: Int): String {
    val m10 = n % 10
    val m100 = n % 100
    val w = when {
        m10 == 1 && m100 != 11 -> "трек"
        m10 in 2..4 && m100 !in 12..14 -> "трека"
        else -> "треков"
    }
    return "$n $w"
}

@Composable
private fun Hint(text: String) = Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) {
    Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun TrackRow(
    t: Track,
    current: Boolean,
    playing: Boolean,
    liked: Boolean,
    mine: Boolean,
    onPlay: () -> Unit,
    onLike: () -> Unit,
    onAdd: () -> Unit,
    onMenu: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth()
            .background(if (current) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.5f) else Color.Transparent)
            .clickable(onClick = onPlay)
            .padding(start = 16.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TrackCover(t, 44.dp, playing)
        Column(Modifier.weight(1f).padding(start = 12.dp)) {
            Text(
                t.title.ifBlank { "Без названия" },
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                color = if (current) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
            )
            if (t.artist.isNotBlank()) Text(t.artist, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        IconButton(onClick = onLike) { LineIcon(if (liked) LineIcons.LikeFilled else LineIcons.Like, 22.dp, tint = if (liked) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant) }
        if (!mine) IconButton(onClick = onAdd) { LineIcon(LineIcons.Plus) }
        IconButton(onClick = onMenu) { LineIcon(LineIcons.Dots) }
    }
}

@Composable
private fun NameDialog(title: String, initial: String, onDismiss: () -> Unit, onSave: (String) -> Unit) {
    var name by remember { mutableStateOf(initial) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { SiteField(value = name, onValueChange = { name = it.take(100) }, placeholder = { Text("Название") }, singleLine = true) },
        confirmButton = { TextButton(onClick = { onSave(name) }, enabled = name.isNotBlank()) { Text("Сохранить") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Отмена") } },
    )
}

// ---------- Плеер внизу и на весь экран ----------

/** Полоска над вкладками, пока что-то играет; нажатие открывает большой плеер. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MiniPlayer() {
    val p by MusicPlayer.state.collectAsStateWithLifecycle()
    val t = p.current ?: return
    var full by remember { mutableStateOf(false) }
    if (full) {
        ModalBottomSheet(onDismissRequest = { full = false }, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) { FullPlayer(p) }
    }
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh) {
        Column {
            if (p.duration > 0) {
                LinearProgressIndicator(
                    progress = { (p.position.toFloat() / p.duration).coerceIn(0f, 1f) },
                    modifier = Modifier.fillMaxWidth().height(2.dp),
                    drawStopIndicator = {},
                )
            }
            Row(Modifier.fillMaxWidth().clickable { full = true }.padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                TrackCover(t, 38.dp, p.playing)
                Column(Modifier.weight(1f).padding(start = 10.dp)) {
                    Text(t.title.ifBlank { "Без названия" }, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (t.artist.isNotBlank()) Text(t.artist, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconButton(onClick = MusicPlayer::toggle) { LineIcon(if (p.playing) LineIcons.Pause else LineIcons.Play, 24.dp) }
                IconButton(onClick = MusicPlayer::next, enabled = p.index < p.queue.size - 1 || p.repeat == 1 || p.shuffle) { LineIcon(LineIcons.Next, 26.dp) }
                IconButton(onClick = MusicPlayer::stop) { LineIcon(LineIcons.Close, 20.dp, tint = MaterialTheme.colorScheme.onSurfaceVariant) }
            }
        }
    }
}

@Composable
private fun FullPlayer(p: PlayerState) {
    val t = p.current ?: return
    var dragging by remember { mutableStateOf<Float?>(null) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        TrackCover(t, 220.dp, p.playing)
        Text(t.title.ifBlank { "Без названия" }, fontWeight = FontWeight.Bold, fontSize = 20.sp, modifier = Modifier.padding(top = 20.dp), maxLines = 2, overflow = TextOverflow.Ellipsis)
        if (t.artist.isNotBlank()) Text(t.artist, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Slider(
            value = dragging ?: if (p.duration > 0) p.position.toFloat() / p.duration else 0f,
            onValueChange = { dragging = it },
            onValueChangeFinished = {
                dragging?.let { MusicPlayer.seek((it * p.duration).toLong()) }
                dragging = null
            },
            enabled = p.duration > 0,
            modifier = Modifier.padding(top = 16.dp),
        )
        Row(Modifier.fillMaxWidth()) {
            Text(mediaTime((dragging?.let { it * p.duration } ?: p.position.toFloat()) / 1000.0), fontSize = 12.sp, modifier = Modifier.weight(1f))
            Text(mediaTime(p.duration / 1000.0), fontSize = 12.sp)
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
            IconButton(onClick = { MusicPlayer.setShuffle(!p.shuffle) }) {
                LineIcon(LineIcons.Shuffle, 22.dp, tint = if (p.shuffle) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
            }
            IconButton(onClick = MusicPlayer::previous) { LineIcon(LineIcons.Prev, 26.dp) }
            FilledIconButton(onClick = MusicPlayer::toggle, modifier = Modifier.size(64.dp)) { LineIcon(if (p.playing) LineIcons.Pause else LineIcons.Play, 24.dp) }
            IconButton(onClick = MusicPlayer::next) { LineIcon(LineIcons.Next, 26.dp) }
            IconButton(onClick = { MusicPlayer.setRepeat((p.repeat + 1) % 3) }) {
                Box {
                    LineIcon(LineIcons.Repeat, 22.dp, tint = if (p.repeat > 0) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
                    if (p.repeat == 2) Text("1", fontSize = 9.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.align(Alignment.Center))
                }
            }
        }
        if (p.queue.size > 1) Text("${p.index + 1} из ${p.queue.size}", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp))
    }
}

/** Музыка другого человека целиком («Показать всё» во вкладке «Музыка» профиля): слушать и добавлять к себе. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun UserMusicScreen(userId: Int, onBack: () -> Unit) {
    var tracks by remember(userId) { mutableStateOf<List<Track>?>(null) }
    var error by remember(userId) { mutableStateOf<String?>(null) }
    val player by MusicPlayer.state.collectAsStateWithLifecycle()
    val snack = remember { SnackbarHostState() }
    val scope = rememberCoroutineScope()
    LaunchedEffect(userId) {
        val r = apollo.query(MyMusicQuery(userId, MUSIC_PAGE, 1)).execute()
        tracks = r.data?.getMusic?.map { it.trackFields.toTrack() }
        error = if (tracks == null) r.errorText() ?: "Не загрузилось" else null
    }
    Scaffold(
        snackbarHost = { SnackbarHost(snack) },
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = { Text("Музыка", fontWeight = FontWeight.Bold) },
            )
        },
    ) { padding ->
        val list = tracks
        when {
            list == null && error == null -> Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            list == null -> Hint(error.orEmpty())
            list.isEmpty() -> Box(Modifier.padding(padding)) { Hint("Пока нет музыки") }
            else -> LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 96.dp)) {
                items(list.size) { i ->
                    val t = list[i]
                    val current = player.current?.file == t.file
                    Row(
                        Modifier.fillMaxWidth()
                            .background(if (current) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.5f) else Color.Transparent)
                            .clickable { MusicPlayer.play(list, i) }
                            .padding(start = 16.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TrackCover(t, 44.dp, current && player.playing)
                        Column(Modifier.weight(1f).padding(start = 12.dp)) {
                            Text(t.title.ifBlank { "Без названия" }, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (t.artist.isNotBlank()) Text(t.artist, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        IconButton(onClick = {
                            scope.launch {
                                val r = apollo.mutation(AddMusicMutation(t.id)).execute()
                                snack.showSnackbar(if (r.data?.addMusic != null) "Добавлено в вашу музыку" else r.errorText() ?: "Не получилось")
                            }
                        }) { LineIcon(LineIcons.Plus) }
                    }
                }
            }
        }
    }
}
