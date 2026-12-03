package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.AllVideosQuery
import ru.anidale.app.graphql.AnimeCatalogQuery
import ru.anidale.app.graphql.FeedQuery
import ru.anidale.app.graphql.fragment.AnimeCard
import ru.anidale.app.graphql.fragment.UserVideoFields

/** Клипы — ролики, прикреплённые к записям; «Видео» — все ролики сайта. */
private fun UserVideoFields.isClip() = postId != null

/** Стрелка «смотреть ещё» у заголовка подборки. */
private val Chevron = androidx.compose.ui.graphics.vector.ImageVector.Builder("chevron", 24.dp, 24.dp, 24f, 24f).apply {
    addPath(
        androidx.compose.ui.graphics.vector.PathParser().parsePathString("M9 5l7 7-7 7").toNodes(),
        stroke = androidx.compose.ui.graphics.SolidColor(Color.Black),
        strokeLineWidth = 2f,
        strokeLineCap = androidx.compose.ui.graphics.StrokeCap.Round,
        strokeLineJoin = androidx.compose.ui.graphics.StrokeJoin.Round,
    )
}.build()

@Composable
private fun SectionHeader(title: String, onMore: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onMore).padding(start = 16.dp, end = 10.dp, top = 16.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, fontWeight = FontWeight.Bold, fontSize = 20.sp)
        Spacer(Modifier.width(4.dp))
        LineIcon(Chevron, 22.dp, tint = MaterialTheme.colorScheme.primary)
    }
}

/** Плитка ролика: у роликов нет кадров-превью, поэтому тёмная подложка со значком и названием. */
@Composable
private fun VideoTile(v: UserVideoFields, modifier: Modifier, onClick: () -> Unit) {
    Box(
        modifier.clip(RoundedCornerShape(10.dp))
            .background(Brush.linearGradient(listOf(Color(0xFF2A1414), Color(0xFF111111))))
            .clickable(onClick = onClick),
    ) {
        Box(Modifier.align(Alignment.Center).size(44.dp).clip(RoundedCornerShape(50)).background(Color.White.copy(alpha = 0.18f)), contentAlignment = Alignment.Center) {
            LineIcon(LineIcons.Play, 22.dp, tint = Color.White)
        }
        Text(
            v.title.ifBlank { "Видео" },
            color = Color.White,
            fontSize = 12.sp,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.align(Alignment.BottomStart).padding(8.dp),
        )
    }
}

// ---------- Вкладка «Видео» ----------

data class VideoHubState(
    val loading: Boolean = true,
    val clips: List<UserVideoFields> = emptyList(),
    val videos: List<UserVideoFields> = emptyList(),
    val anime: List<AnimeCard> = emptyList(),
)

class VideoHubViewModel : ViewModel() {
    private val _state = MutableStateFlow(VideoHubState())
    val state: StateFlow<VideoHubState> = _state.asStateFlow()

    init {
        viewModelScope.launch {
            val all = apollo.query(AllVideosQuery(Optional.present(60), Optional.present(0))).execute().data?.getAllVideos?.map { it.userVideoFields }.orEmpty()
            val anime = apollo.query(AnimeCatalogQuery(Optional.Absent, Optional.present("new"), Optional.present(12), Optional.present(0))).execute()
                .data?.animeCatalog?.items?.map { it.animeCard }.orEmpty()
            _state.update { VideoHubState(false, all.filter { it.isClip() }.take(10), all.take(10), anime) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VideoHubScreen(onClips: () -> Unit, onAnime: () -> Unit, onVideos: () -> Unit, onRelease: (Int) -> Unit) {
    val vm: VideoHubViewModel = viewModel { VideoHubViewModel() }
    val s by vm.state.collectAsStateWithLifecycle()
    var playing by remember { mutableStateOf<String?>(null) }
    playing?.let { VideoViewer(it) { playing = null } }
    Scaffold(topBar = { TopAppBar(title = { Text("Видео", fontWeight = FontWeight.Bold) }) }) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 16.dp)) {
            if (s.loading) {
                item { Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                return@LazyColumn
            }
            // Клипы — вертикальные плитки
            item { SectionHeader("Клипы", onClips) }
            item {
                if (s.clips.isEmpty()) EmptyRow("Клипов пока нет")
                else LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(s.clips, key = { "c" + it.id }) { v -> VideoTile(v, Modifier.width(120.dp).aspectRatio(9f / 16f)) { playing = storageUrl(v.file) } }
                }
            }
            // Аниме — постеры
            item { SectionHeader("Аниме", onAnime) }
            item {
                if (s.anime.isEmpty()) EmptyRow("Каталог пока пуст")
                else LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    items(s.anime, key = { "a" + it.id }) { c -> ReleaseCard(c, Modifier.width(120.dp)) { onRelease(c.id) } }
                }
            }
            // Видео — широкие плитки
            item { SectionHeader("Видео", onVideos) }
            item {
                if (s.videos.isEmpty()) EmptyRow("Видео пока нет")
                else LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    items(s.videos, key = { "v" + it.id }) { v -> VideoTile(v, Modifier.width(240.dp).aspectRatio(16f / 9f)) { playing = storageUrl(v.file) } }
                }
            }
        }
    }
}

@Composable
private fun EmptyRow(text: String) = Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp))

// ---------- Лента роликов с поиском ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VideoFeedScreen(clips: Boolean, onBack: () -> Unit, onProfile: (Int) -> Unit, onPost: (Int) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    var items by remember { mutableStateOf<List<UserVideoFields>>(emptyList()) }
    var offset by remember { mutableStateOf(0) }
    var loading by remember { mutableStateOf(false) }
    var end by remember { mutableStateOf(false) }
    var playing by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val list = rememberLazyListState()
    fun loadMore() {
        if (loading || end) return
        loading = true
        scope.launch {
            val page = apollo.query(AllVideosQuery(Optional.present(30), Optional.present(offset))).execute().data?.getAllVideos?.map { it.userVideoFields }
            if (page == null) {
                end = true
            } else {
                offset += page.size
                items = items + page.filter { (!clips || it.isClip()) && items.none { e -> e.id == it.id } }
                end = page.size < 30
            }
            loading = false
        }
    }
    LaunchedEffect(Unit) { loadMore() }
    val nearEnd by remember { derivedStateOf { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 3 } }
    LaunchedEffect(nearEnd, items.size) { if (nearEnd) loadMore() }
    playing?.let { VideoViewer(it) { playing = null } }
    val q = query.trim().lowercase()
    val shown = if (q.isEmpty()) items else items.filter { it.title.lowercase().contains(q) || it.user.ownerFields.login.orEmpty().lowercase().contains(q) }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = onBack) { BackArrow() } },
                title = {
                    SiteField(
                        query,
                        { query = it },
                        placeholder = { Text(if (clips) "Поиск клипов" else "Поиск видео") },
                        singleLine = true,
                        leadingIcon = { SiteIcon("search", 20.dp) },
                        modifier = Modifier.fillMaxWidth().padding(end = 12.dp),
                    )
                },
            )
        },
    ) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding), state = list, contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            items(shown, key = { it.id }) { v ->
                Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceContainerLowest)) {
                    VideoTile(v, Modifier.fillMaxWidth().aspectRatio(16f / 9f)) { playing = storageUrl(v.file) }
                    Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        val u = v.user.ownerFields
                        Box(Modifier.clickable { u.id?.let(onProfile) }) { Avatar(u.avatar.orEmpty(), 32.dp) }
                        Column(Modifier.weight(1f).padding(start = 10.dp)) {
                            Text(v.title.ifBlank { "Видео" }, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text(u.login.orEmpty() + " · " + shortTime(v.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (v.postId != null) TextButton(onClick = { onPost(v.postId) }) { Text("Запись") }
                    }
                }
            }
            if (loading) item { Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(26.dp)) } }
            else if (shown.isEmpty()) item { Text(if (q.isEmpty()) "Пока пусто" else "Ничего не нашлось", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp)) }
        }
    }
}

// ---------- Вкладка «Поиск»: сетка с подгрузкой ----------

sealed interface ExploreItem {
    val key: String
    data class Image(val postId: Int, val path: String, override val key: String) : ExploreItem
    data class Anime(val card: AnimeCard, override val key: String = "a" + card.id) : ExploreItem
    data class Clip(val video: UserVideoFields, override val key: String = "v" + video.id) : ExploreItem
}

data class ExploreState(val items: List<ExploreItem> = emptyList(), val loading: Boolean = false, val end: Boolean = false)

/** Сетка «Поиска»: фото из записей людей и сообществ вперемешку с постерами аниме и клипами. */
class ExploreViewModel : ViewModel() {
    private val _state = MutableStateFlow(ExploreState())
    val state: StateFlow<ExploreState> = _state.asStateFlow()
    private var feedPage = 1
    private var animeOffset = 0
    private var videoOffset = 0
    private var feedEnd = false
    private var animeEnd = false
    private var videoEnd = false

    init {
        loadMore()
    }

    fun refresh() {
        feedPage = 1; animeOffset = 0; videoOffset = 0
        feedEnd = false; animeEnd = false; videoEnd = false
        _state.value = ExploreState()
        loadMore()
    }

    fun loadMore() {
        val s = _state.value
        if (s.loading || s.end) return
        _state.update { it.copy(loading = true) }
        viewModelScope.launch {
            val images = if (feedEnd) emptyList() else {
                val posts = apollo.query(FeedQuery(FEED_PAGE, feedPage)).execute().data?.getPosts?.map { it.postFields.toModel() }
                if (posts == null || posts.size < FEED_PAGE) feedEnd = true
                feedPage++
                posts.orEmpty().flatMap { p -> p.images.mapIndexed { i, img -> ExploreItem.Image(p.id, img.small.ifBlank { img.medium }, "p${p.id}-$i") } }
            }
            val anime = if (animeEnd) emptyList() else {
                val list = apollo.query(AnimeCatalogQuery(Optional.Absent, Optional.present("new"), Optional.present(6), Optional.present(animeOffset))).execute()
                    .data?.animeCatalog?.items?.map { it.animeCard }
                if (list == null || list.size < 6) animeEnd = true
                animeOffset += list?.size ?: 0
                list.orEmpty().map { ExploreItem.Anime(it) }
            }
            val clips = if (videoEnd) emptyList() else {
                val list = apollo.query(AllVideosQuery(Optional.present(12), Optional.present(videoOffset))).execute().data?.getAllVideos?.map { it.userVideoFields }
                if (list == null || list.size < 12) videoEnd = true
                videoOffset += list?.size ?: 0
                list.orEmpty().filter { it.isClip() }.map { ExploreItem.Clip(it) }
            }
            // Вперемешку: на каждые несколько фото — постер или клип
            val mixed = mutableListOf<ExploreItem>()
            val extra = (anime + clips).toMutableList()
            images.forEachIndexed { i, img ->
                mixed += img
                if (i % 3 == 2 && extra.isNotEmpty()) mixed += extra.removeAt(0)
            }
            mixed += extra
            _state.update { st ->
                val known = st.items.map { it.key }.toSet()
                st.copy(items = st.items + mixed.filter { it.key !in known }, loading = false, end = feedEnd && animeEnd && videoEnd)
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ExploreScreen(onSearch: () -> Unit, onPost: (Int) -> Unit, onRelease: (Int) -> Unit) {
    val vm: ExploreViewModel = viewModel { ExploreViewModel() }
    val s by vm.state.collectAsStateWithLifecycle()
    val grid = rememberLazyGridState()
    var playing by remember { mutableStateOf<String?>(null) }
    playing?.let { VideoViewer(it) { playing = null } }
    val nearEnd by remember { derivedStateOf { (grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= grid.layoutInfo.totalItemsCount - 9 } }
    LaunchedEffect(nearEnd, s.items.size) { if (nearEnd) vm.loadMore() }
    Scaffold(
        topBar = {
            TopAppBar(
                title = {
                    // Строка поиска: открывает поиск по людям, записям, музыке и сообществам
                    Row(
                        Modifier.fillMaxWidth().padding(end = 12.dp).clip(RoundedCornerShape(10.dp))
                            .background(MaterialTheme.colorScheme.surfaceContainerLowest).clickable(onClick = onSearch).padding(horizontal = 14.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SiteIcon("search", 20.dp)
                        Text("  Поиск", fontSize = 16.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                },
            )
        },
    ) { padding ->
        PullToRefreshBox(isRefreshing = false, onRefresh = vm::refresh, modifier = Modifier.fillMaxSize().padding(padding)) {
            LazyVerticalGrid(
                GridCells.Fixed(3),
                state = grid,
                modifier = Modifier.fillMaxSize(),
                horizontalArrangement = Arrangement.spacedBy(2.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                items(s.items.size, key = { s.items[it].key }) { i ->
                    val cell = Modifier.aspectRatio(1f).background(MaterialTheme.colorScheme.surfaceContainerHighest)
                    when (val it = s.items[i]) {
                        is ExploreItem.Image -> AsyncImage(imageUrl(it.path), null, cell.clickable { onPost(it.postId) }, contentScale = ContentScale.Crop)
                        is ExploreItem.Anime -> Box(cell.clickable { onRelease(it.card.id) }) {
                            animeImage(it.card.poster)?.let { url -> AsyncImage(url, it.card.title, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
                            SiteIcon("manga", 18.dp, modifier = Modifier.align(Alignment.TopEnd).padding(4.dp), tint = Color.White)
                        }
                        is ExploreItem.Clip -> VideoTile(it.video, cell) { playing = storageUrl(it.video.file) }
                    }
                }
                if (s.loading) item(span = { GridItemSpan(maxLineSpan) }) {
                    Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(26.dp)) }
                }
                if (!s.loading && s.items.isEmpty()) item(span = { GridItemSpan(maxLineSpan) }) {
                    Text("Пока нечего показать", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(32.dp))
                }
            }
        }
    }
}
