package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.AllVideosQuery
import ru.anidale.app.graphql.CreatePhotoMutation
import ru.anidale.app.graphql.CreateVideoMutation
import ru.anidale.app.graphql.PhotosQuery
import ru.anidale.app.graphql.RemovePhotoMutation
import ru.anidale.app.graphql.RemoveVideoMutation
import ru.anidale.app.graphql.SavePhotoMutation
import ru.anidale.app.graphql.SaveVideoMutation
import ru.anidale.app.graphql.SavedPhotosQuery
import ru.anidale.app.graphql.SavedVideosQuery
import ru.anidale.app.graphql.SearchQuery
import ru.anidale.app.graphql.VideosQuery
import ru.anidale.app.graphql.fragment.PhotoFields
import ru.anidale.app.graphql.fragment.UserVideoFields

@Composable
private fun Back(onBack: () -> Unit) = IconButton(onClick = onBack) { Text("←", fontSize = 22.sp) }

@Composable
private fun Hint(text: String) = Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) {
    Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun Spinner() = Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }

// ---------- Поиск ----------

private val SearchTabs = listOf("all" to "Всё", "users" to "Люди", "posts" to "Записи", "music" to "Музыка", "communities" to "Сообщества")

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SearchScreen(me: Me, onBack: () -> Unit, onProfile: (Int) -> Unit, onCommunity: (Int) -> Unit, onComments: (FeedPost) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    var tab by rememberSaveable { mutableStateOf("all") }
    var result by remember { mutableStateOf<SearchQuery.Search?>(null) }
    var loading by remember { mutableStateOf(false) }
    val player by MusicPlayer.state.collectAsStateWithLifecycle()
    LaunchedEffect(query, tab) {
        val q = query.trim()
        if (q.length < 2) {
            result = null
            return@LaunchedEffect
        }
        delay(350)
        loading = true
        result = apollo.query(SearchQuery(q, Optional.present(tab), 30, 1)).execute().data?.search
        loading = false
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = {
                    OutlinedTextField(
                        value = query,
                        onValueChange = { query = it },
                        placeholder = { Text("Люди, записи, музыка, #теги") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().padding(end = 12.dp),
                    )
                },
            )
        },
    ) { padding ->
        val open = LocalOpener.current
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 24.dp)) {
            item {
                Row(Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SearchTabs.forEach { (v, label) -> FilterChip(selected = tab == v, onClick = { tab = v }, label = { Text(label) }) }
                }
            }
            val q = query.trim()
            if (q.startsWith("#") && q.length > 1) {
                item { MenuAction("Записи с тегом $q") { open.tag(q.drop(1)) } }
            }
            val r = result
            when {
                q.length < 2 -> item { Hint("Введите хотя бы два символа") }
                loading && r == null -> item { Spinner() }
                r == null -> item { Hint("Не удалось выполнить поиск") }
                r.users.isEmpty() && r.posts.isEmpty() && r.music.isEmpty() && r.communities.isEmpty() -> item { Hint("Ничего не нашлось") }
                else -> {
                    if (r.users.isNotEmpty()) {
                        item { Section("Люди", r.usersTotal, if (tab == "all" && r.usersTotal > r.users.size) ({ tab = "users" }) else null) }
                        items(r.users, key = { "u" + it.id }) { u ->
                            Row(Modifier.fillMaxWidth().clickable { onProfile(u.id) }.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                                Avatar(u.avatar, 44.dp)
                                Column(Modifier.padding(start = 12.dp)) {
                                    Text(u.login, fontWeight = FontWeight.SemiBold)
                                    u.status?.takeIf { it.isNotBlank() }?.let { Text(it, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1) }
                                }
                            }
                        }
                    }
                    if (r.communities.isNotEmpty()) {
                        item { Section("Сообщества", r.communitiesTotal, if (tab == "all" && r.communitiesTotal > r.communities.size) ({ tab = "communities" }) else null) }
                        items(r.communities, key = { "c" + it.communityCard.id }) { c ->
                            val card = c.communityCard
                            Row(Modifier.fillMaxWidth().clickable { onCommunity(card.id) }.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                                Avatar(card.avatar, 44.dp)
                                Column(Modifier.padding(start = 12.dp)) {
                                    Text(card.name, fontWeight = FontWeight.SemiBold)
                                    Text(membersWord(card.membersCount), fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    }
                    if (r.music.isNotEmpty()) {
                        item { Section("Музыка", r.musicTotal, if (tab == "all" && r.musicTotal > r.music.size) ({ tab = "music" }) else null) }
                        val tracks = r.music.map { m -> m.trackFields.let { Track(it.id ?: 0, it.title.orEmpty(), it.artist.orEmpty(), it.file.orEmpty()) } }
                        items(tracks.size) { i ->
                            val t = tracks[i]
                            val current = player.current?.file == t.file
                            Row(
                                Modifier.fillMaxWidth().clickable { if (current) MusicPlayer.toggle() else MusicPlayer.play(tracks, i) }.padding(horizontal = 16.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                TrackCover(t, 40.dp, current && player.playing)
                                Column(Modifier.padding(start = 12.dp)) {
                                    Text(t.title.ifBlank { "Без названия" }, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    if (t.artist.isNotBlank()) Text(t.artist, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    }
                    if (r.posts.isNotEmpty()) {
                        item { Section("Записи", r.postsTotal, if (tab == "all" && r.postsTotal > r.posts.size) ({ tab = "posts" }) else null) }
                        items(r.posts, key = { "p" + it.postFields.id }) { p ->
                            val post = p.postFields.toModel()
                            Box(Modifier.padding(horizontal = 10.dp, vertical = 5.dp)) {
                                PostCard(
                                    post, onLike = {}, onComments = { onComments(post) }, onRepost = {}, onMenu = { open.post(post.id) },
                                    onPhoto = { _, _ -> open.post(post.id) }, onVideo = { open.post(post.id) }, onTrack = {}, onVote = { _, _ -> open.post(post.id) },
                                    onRetract = {}, onProfile = onProfile,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Section(title: String, total: Int, onMore: (() -> Unit)?) {
    Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 14.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Text("$title · $total", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.weight(1f))
        if (onMore != null) TextButton(onClick = onMore) { Text("Все") }
    }
}

// ---------- Хэштег и одна запись ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TagScreen(me: Me, tag: String, onBack: () -> Unit, onComments: (FeedPost) -> Unit, onProfile: (Int) -> Unit) {
    val vm: TagPostsViewModel = viewModel(key = "tag-$tag") { TagPostsViewModel(tag) }
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text("#$tag", fontWeight = FontWeight.Bold) }) }) { padding ->
        PostList(me, vm, Modifier.padding(padding), onComments = onComments, onProfile = onProfile, emptyText = "Записей с этим тегом пока нет")
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PostScreen(me: Me, id: Int, onBack: () -> Unit, onComments: (FeedPost) -> Unit, onProfile: (Int) -> Unit) {
    val vm: SinglePostViewModel = viewModel(key = "post-$id") { SinglePostViewModel(id) }
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text("Запись", fontWeight = FontWeight.Bold) }) }) { padding ->
        PostList(me, vm, Modifier.padding(padding), onComments = onComments, onProfile = onProfile, emptyText = "Запись удалена или недоступна")
    }
}

// ---------- Фото ----------

/** Фото человека (из записей и альбома); свои — с загрузкой и удалением, вкладка «Сохранённые». */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class)
@Composable
fun PhotosScreen(me: Me, userId: Int, onBack: () -> Unit, onPost: (Int) -> Unit) {
    val mine = userId == me.id
    var saved by rememberSaveable { mutableStateOf(false) }
    var photos by remember { mutableStateOf<List<PhotoFields>?>(null) }
    var total by remember { mutableStateOf(0) }
    var end by remember { mutableStateOf(false) }
    var viewer by remember { mutableStateOf<Int?>(null) }
    var menuFor by remember { mutableStateOf<PhotoFields?>(null) }
    var busy by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(notice) { notice?.let { snack.showSnackbar(it); notice = null } }

    suspend fun load(reset: Boolean) {
        val offset = if (reset) 0 else photos?.size ?: 0
        val page = if (saved) {
            apollo.query(SavedPhotosQuery(Optional.present(60), Optional.present(offset))).execute().data?.getSavedPhotos?.map { it.photoFields }
        } else {
            apollo.query(PhotosQuery(userId, Optional.present(60), Optional.present(offset))).execute().data?.let { d ->
                total = d.photosCount
                d.getPhotos.map { it.photoFields }
            }
        } ?: emptyList()
        photos = (if (reset) emptyList() else photos.orEmpty()) + page
        end = page.size < 60
    }
    LaunchedEffect(userId, saved) { photos = null; load(true) }
    val pick = rememberMediaPicker { picked ->
        busy = true
        scope.launch {
            picked.filter { !it.isVideo }.forEach { f ->
                val r = apollo.mutation(CreatePhotoMutation(f.upload)).execute()
                if (r.data == null) notice = r.errorText() ?: "Не загрузилось"
            }
            load(true)
            busy = false
        }
    }
    val list = photos
    viewer?.let { start -> list?.let { PhotoViewer(it.map { p -> imageUrl(p.high.ifBlank { p.medium }) }, start) { viewer = null } } }
    menuFor?.let { p ->
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            if (p.postId != null) MenuAction("Открыть запись") { onPost(p.postId); menuFor = null }
            if (p.ownerId == me.id) {
                if (p.source == "ALBUM") MenuAction("Удалить фото", danger = true) {
                    menuFor = null
                    scope.launch {
                        if (apollo.mutation(RemovePhotoMutation(p.id)).execute().data?.removePhoto == true) photos = photos?.filter { it.id != p.id }
                        else notice = "Не удалось удалить"
                    }
                }
            } else {
                MenuAction(if (p.saved) "Убрать из сохранённых" else "Сохранить себе") {
                    menuFor = null
                    scope.launch {
                        val ok = apollo.mutation(SavePhotoMutation(p.source, p.id, !p.saved)).execute().data?.savePhoto == true
                        if (ok) {
                            photos = if (saved && p.saved) photos?.filter { it.id != p.id } else photos?.map { if (it.id == p.id && it.source == p.source) it.copy(saved = !p.saved) else it }
                            notice = if (p.saved) "Убрано из сохранённых" else "Сохранено"
                        }
                    }
                }
            }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text(if (saved) "Сохранённые фото" else if (total > 0) "Фото · $total" else "Фото", fontWeight = FontWeight.Bold) },
                actions = { if (mine && !saved) TextButton(onClick = pick, enabled = !busy) { Text(if (busy) "Загрузка…" else "＋ Добавить") } },
            )
        },
        snackbarHost = { SnackbarHost(snack) },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            if (mine) {
                Row(Modifier.padding(horizontal = 12.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(selected = !saved, onClick = { saved = false }, label = { Text("Мои фото") })
                    FilterChip(selected = saved, onClick = { saved = true }, label = { Text("Сохранённые") })
                }
            }
            when {
                list == null -> Spinner()
                list.isEmpty() -> Hint(if (saved) "Сохраняйте чужие фото через меню — они появятся здесь" else "Фото пока нет")
                else -> LazyVerticalGrid(GridCells.Adaptive(110.dp), contentPadding = PaddingValues(2.dp), horizontalArrangement = Arrangement.spacedBy(2.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    items(list.size) { i ->
                        val p = list[i]
                        if (i == list.size - 1 && !end) LaunchedEffect(list.size) { load(false) }
                        AsyncImage(
                            imageUrl(p.small.ifBlank { p.medium }),
                            null,
                            Modifier.aspectRatio(1f).background(MaterialTheme.colorScheme.surfaceVariant).combinedClickable(onClick = { viewer = i }, onLongClick = { menuFor = p }),
                            contentScale = ContentScale.Crop,
                        )
                    }
                }
            }
        }
    }
}

// ---------- Видео ----------

/** userId = null — все видео сайта; иначе видео человека (свои — с загрузкой и сохранёнными). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VideosScreen(me: Me, userId: Int?, onBack: () -> Unit, onPost: (Int) -> Unit, onProfile: (Int) -> Unit) {
    val mine = userId == me.id
    var saved by rememberSaveable { mutableStateOf(false) }
    var videos by remember { mutableStateOf<List<UserVideoFields>?>(null) }
    var total by remember { mutableStateOf(0) }
    var canUpload by remember { mutableStateOf(false) }
    var end by remember { mutableStateOf(false) }
    var playing by remember { mutableStateOf<String?>(null) }
    var menuFor by remember { mutableStateOf<UserVideoFields?>(null) }
    var busy by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(notice) { notice?.let { snack.showSnackbar(it); notice = null } }

    suspend fun load(reset: Boolean) {
        val offset = if (reset) 0 else videos?.size ?: 0
        val page = when {
            saved -> apollo.query(SavedVideosQuery(Optional.present(30), Optional.present(offset))).execute().data?.getSavedVideos?.map { it.userVideoFields }
            userId == null -> apollo.query(AllVideosQuery(Optional.present(30), Optional.present(offset))).execute().data?.getAllVideos?.map { it.userVideoFields }
            else -> apollo.query(VideosQuery(userId, Optional.present(30), Optional.present(offset))).execute().data?.let { d ->
                total = d.videosCount
                canUpload = d.videoUpload
                d.getVideos.map { it.userVideoFields }
            }
        } ?: emptyList()
        videos = (if (reset) emptyList() else videos.orEmpty()) + page
        end = page.size < 30
    }
    LaunchedEffect(userId, saved) { videos = null; load(true) }
    val pick = rememberFilePicker("video/*") { picked ->
        busy = true
        scope.launch {
            picked.forEach { f ->
                val r = apollo.mutation(CreateVideoMutation(f.upload, Optional.present(f.name.substringBeforeLast('.')))).execute()
                if (r.data == null) notice = r.errorText() ?: "Не загрузилось"
            }
            load(true)
            busy = false
        }
    }
    playing?.let { VideoViewer(it) { playing = null } }
    menuFor?.let { v ->
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            Text(v.title.ifBlank { "Видео" }, fontWeight = FontWeight.Bold, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            if (v.postId != null) MenuAction("Открыть запись") { onPost(v.postId); menuFor = null }
            MenuAction("Автор: ${v.user.ownerFields.login.orEmpty()}") { v.user.ownerFields.id?.let(onProfile); menuFor = null }
            if (v.user.ownerFields.id == me.id) {
                if (v.postId == null) MenuAction("Удалить видео", danger = true) {
                    menuFor = null
                    scope.launch {
                        if (apollo.mutation(RemoveVideoMutation(v.id)).execute().data?.removeVideo == true) videos = videos?.filter { it.id != v.id }
                        else notice = "Не удалось удалить"
                    }
                }
            } else {
                MenuAction(if (v.saved == true) "Убрать из сохранённых" else "Сохранить себе") {
                    menuFor = null
                    scope.launch {
                        val want = v.saved != true
                        if (apollo.mutation(SaveVideoMutation(v.id, want)).execute().data?.saveVideo == true) {
                            videos = if (saved && !want) videos?.filter { it.id != v.id } else videos?.map { if (it.id == v.id) it.copy(saved = want) else it }
                            notice = if (want) "Сохранено" else "Убрано из сохранённых"
                        }
                    }
                }
            }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text(if (saved) "Сохранённые видео" else if (userId == null) "Видео" else if (total > 0) "Видео · $total" else "Видео", fontWeight = FontWeight.Bold) },
                actions = { if (mine && !saved && canUpload) TextButton(onClick = pick, enabled = !busy) { Text(if (busy) "Загрузка…" else "＋ Загрузить") } },
            )
        },
        snackbarHost = { SnackbarHost(snack) },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            if (mine) {
                Row(Modifier.padding(horizontal = 12.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(selected = !saved, onClick = { saved = false }, label = { Text("Мои видео") })
                    FilterChip(selected = saved, onClick = { saved = true }, label = { Text("Сохранённые") })
                }
            }
            val list = videos
            when {
                list == null -> Spinner()
                list.isEmpty() -> Hint(if (saved) "Сохранённых видео пока нет" else "Видео пока нет")
                else -> LazyVerticalGrid(GridCells.Adaptive(160.dp), contentPadding = PaddingValues(10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    items(list.size) { i ->
                        val v = list[i]
                        if (i == list.size - 1 && !end) LaunchedEffect(list.size) { load(false) }
                        VideoCard(v, onPlay = { playing = storageUrl(v.file) }, onMenu = { menuFor = v })
                    }
                }
            }
        }
    }
}

@Composable
private fun VideoCard(v: UserVideoFields, onPlay: () -> Unit, onMenu: () -> Unit) {
    Column(Modifier.clickable(onClick = onPlay)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp)).background(Color(0xFF1B1B1B)), contentAlignment = Alignment.Center) {
            Text("▶", color = Color.White, fontSize = 28.sp)
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).padding(top = 4.dp)) {
                Text(v.title.ifBlank { "Видео" }, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(v.user.ownerFields.login.orEmpty() + " · " + shortTime(v.date), fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
            Text("⋯", fontSize = 18.sp, modifier = Modifier.clickable(onClick = onMenu).padding(6.dp))
        }
    }
}

