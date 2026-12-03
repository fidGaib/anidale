package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import coil3.compose.AsyncImage
import kotlinx.coroutines.delay

/** Причины жалобы — как на сайте (reportPost). */
private val ReportReasons = listOf(
    "spam" to "Спам",
    "abuse" to "Оскорбления",
    "adult" to "Материалы для взрослых",
    "violence" to "Насилие",
    "other" to "Другое",
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FeedScreen(
    me: Me,
    vm: FeedViewModel,
    onComments: (FeedPost) -> Unit,
    onCreate: () -> Unit,
    onProfile: (Int) -> Unit,
    unread: Int = 0,
    onNotifications: () -> Unit = {},
    header: androidx.compose.foundation.lazy.LazyListScope.() -> Unit = {},
    onSearch: () -> Unit = {},
) {
    Scaffold(
        topBar = {
            TopAppBar(
                // Своя аватарка слева — в профиль
                navigationIcon = {
                    Box(Modifier.padding(start = 12.dp, end = 4.dp).clip(androidx.compose.foundation.shape.CircleShape).clickable { onProfile(me.id) }) {
                        Avatar(me.avatar, 34.dp)
                    }
                },
                title = {
                    // Плюсик справа от «Лента» — меню «Создать»
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Лента", fontWeight = FontWeight.Bold)
                        val open = LocalOpener.current
                        IconButton(onClick = open.create) { SiteIcon("plus", 26.dp) }
                    }
                },
                actions = {
                    IconButton(onClick = onSearch) { SiteIcon("search") }
                    IconButton(onClick = onNotifications) {
                        if (unread > 0) {
                            androidx.compose.material3.BadgedBox(badge = { androidx.compose.material3.Badge { Text(if (unread > 99) "99+" else unread.toString()) } }) {
                                SiteIcon("notification")
                            }
                        } else {
                            SiteIcon("notification")
                        }
                    }
                },
            )
        },
    ) { padding ->
        PostList(me, vm, Modifier.padding(padding), onComments = onComments, onProfile = onProfile, emptyText = "Записей пока нет", header = {
            header()
        })
    }
}

/**
 * Записи списком: подгрузка страниц, обновление свайпом, просмотр фото и видео, меню записи.
 * header — то, что стоит над записями (например, шапка профиля).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PostList(
    me: Me,
    vm: PostListViewModel,
    modifier: Modifier = Modifier,
    onComments: (FeedPost) -> Unit,
    onProfile: (Int) -> Unit,
    emptyText: String,
    onRefresh: () -> Unit = {},
    header: LazyListScope.() -> Unit = {},
) {
    val state by vm.state.collectAsStateWithLifecycle()
    val list = rememberLazyListState()
    var photos by remember { mutableStateOf<Pair<List<String>, Int>?>(null) }
    var video by remember { mutableStateOf<String?>(null) }
    var track by remember { mutableStateOf<PostTrack?>(null) }
    var menuFor by remember { mutableStateOf<FeedPost?>(null) }
    var reportFor by remember { mutableStateOf<FeedPost?>(null) }
    var repostFor by remember { mutableStateOf<FeedPost?>(null) }
    var removeFor by remember { mutableStateOf<FeedPost?>(null) }
    var editFor by remember { mutableStateOf<FeedPost?>(null) }
    editFor?.let { post ->
        var text by remember(post.id) { mutableStateOf(post.text) }
        AlertDialog(
            onDismissRequest = { editFor = null },
            title = { Text("Изменить запись") },
            text = { SiteField(value = text, onValueChange = { text = it }, minLines = 4, maxLines = 12) },
            confirmButton = { TextButton(onClick = { vm.edit(post, text); editFor = null }, enabled = text.isNotBlank() || post.images.isNotEmpty() || post.videos.isNotEmpty() || post.poll != null) { Text("Сохранить") } },
            dismissButton = { TextButton(onClick = { editFor = null }) { Text("Отмена") } },
        )
    }
    photos?.let { (urls, start) -> PhotoViewer(urls, start) { photos = null } }
    video?.let { VideoViewer(it) { video = null } }
    // Трек из записи — в общий плеер (играет в фоне), остальные треки записи — следом
    LaunchedEffect(track) {
        track?.let { t ->
            val post = state.posts.firstOrNull { p -> p.tracks.any { it.id == t.id } }
            val list = (post?.tracks ?: listOf(t)).map { Track(it.id, it.title, it.artist, it.file) }
            MusicPlayer.play(list, list.indexOfFirst { it.file == t.file }.coerceAtLeast(0))
            track = null
        }
    }

    LaunchedEffect(state.notice) {
        if (state.notice != null) {
            delay(2500)
            vm.noticeShown()
        }
    }
    // Почти долистали до конца — следующая страница
    val nearEnd by remember { derivedStateOf { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 4 } }
    LaunchedEffect(nearEnd, state.posts.size) { if (nearEnd && state.posts.isNotEmpty()) vm.loadMore() }
    // Просмотры: записи, которые побыли на экране, засчитываются пачкой
    LaunchedEffect(list) {
        androidx.compose.runtime.snapshotFlow { list.layoutInfo.visibleItemsInfo.mapNotNull { it.key as? Int } }
            .collect { ids ->
                delay(1500)
                vm.markViewed(ids)
            }
    }

    menuFor?.let { post ->
        ModalBottomSheet(onDismissRequest = { menuFor = null }) {
            MenuAction(if (post.bookmarked) "Убрать из закладок" else "В закладки") { vm.bookmark(post); menuFor = null }
            MenuAction("Репост к себе") { repostFor = post; menuFor = null }
            if (post.author?.id == me.id) {
                MenuAction("Изменить текст") { editFor = post; menuFor = null }
                if (post.community == null) {
                    MenuAction(if (post.pinned) "Открепить" else "Закрепить на странице") { vm.pin(post); menuFor = null }
                    MenuAction(if (post.archived) "Вернуть из архива" else "В архив") { vm.archive(post); menuFor = null }
                }
                MenuAction("Удалить запись", danger = true) { removeFor = post; menuFor = null }
            }
            else MenuAction("Пожаловаться", danger = true) { reportFor = post; menuFor = null }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    reportFor?.let { post ->
        ModalBottomSheet(onDismissRequest = { reportFor = null }) {
            Text("Пожаловаться на запись", fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            ReportReasons.forEach { (code, title) -> MenuAction(title) { vm.report(post, code); reportFor = null } }
            Spacer(Modifier.navigationBarsPadding().height(12.dp))
        }
    }
    removeFor?.let { post ->
        AlertDialog(
            onDismissRequest = { removeFor = null },
            title = { Text("Удалить запись?") },
            text = { Text("Запись пропадёт со страницы и из ленты. Вернуть нельзя.") },
            confirmButton = { TextButton(onClick = { vm.remove(post); removeFor = null }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removeFor = null }) { Text("Отмена") } },
        )
    }
    repostFor?.let { post ->
        var comment by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { repostFor = null },
            title = { Text("Репост к себе") },
            text = {
                SiteField(
                    value = comment,
                    onValueChange = { comment = it },
                    placeholder = { Text("Комментарий (необязательно)") },
                    maxLines = 4,
                )
            },
            confirmButton = { TextButton(onClick = { vm.repost(post, comment); repostFor = null }) { Text("Опубликовать") } },
            dismissButton = { TextButton(onClick = { repostFor = null }) { Text("Отмена") } },
        )
    }

    PullToRefreshBox(
        isRefreshing = state.refreshing,
        onRefresh = { vm.refresh(); onRefresh() },
        modifier = modifier.fillMaxSize(),
    ) {
        LazyColumn(
            state = list,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 10.dp, end = 10.dp, top = 6.dp, bottom = 88.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            header()
            when {
                state.loading -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                state.posts.isEmpty() -> item {
                    Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) {
                        Text(state.error ?: emptyText, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                else -> items(state.posts, key = { it.id }) { post ->
                    PostCard(
                        post,
                        onLike = { vm.like(post) },
                        onComments = { onComments(post) },
                        onRepost = { repostFor = post },
                        onMenu = { menuFor = post },
                        onPhoto = { urls, i -> photos = urls to i },
                        onVideo = { video = it },
                        onTrack = { track = it },
                        onVote = { poll, ids -> vm.vote(post, poll, ids) },
                        onRetract = { poll -> vm.retract(post, poll) },
                        onProfile = onProfile,
                    )
                }
            }
            if (state.loadingMore) {
                item { Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(26.dp)) } }
            }
        }
        state.notice?.let {
            Surface(
                shape = RoundedCornerShape(20.dp),
                color = MaterialTheme.colorScheme.inverseSurface,
                modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 96.dp),
            ) { Text(it, color = MaterialTheme.colorScheme.inverseOnSurface, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }
        }
    }
}

@Composable
fun PostCard(
    post: FeedPost,
    onLike: () -> Unit,
    onComments: () -> Unit,
    onRepost: () -> Unit,
    onMenu: () -> Unit,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
    onTrack: (PostTrack) -> Unit,
    onVote: (PollModel, List<Int>) -> Unit,
    onRetract: (PollModel) -> Unit,
    onProfile: (Int) -> Unit = {},
) {
    val open = LocalOpener.current
    Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            // Шапка: сообщество или автор, время, меню
            val head = post.community ?: post.author
            Row(
                Modifier.clickable(enabled = head != null) {
                    // Запись сообщества — на страницу сообщества, иначе — к автору
                    if (post.community != null) open.community(post.community.id) else post.author?.let { onProfile(it.id) }
                },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Avatar(head?.avatar.orEmpty(), 42.dp)
                Column(Modifier.weight(1f)) {
                    Text(head?.login ?: "Удалённый пользователь", fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val sub = buildString {
                        append(shortTime(post.date))
                        if (post.community != null && post.author != null) append(" · ${post.author.login}")
                        if (post.edited) append(" · изменено")
                        if (post.pinned) append(" · 📌")
                    }
                    Text(sub, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                TextButton(onClick = onMenu) { LineIcon(LineIcons.Dots) }
            }
            if (post.text.isNotBlank()) ExpandableText(post.text, post.mentions)
            if (post.images.isNotEmpty()) PostAlbum(post.images, onPhoto)
            post.videos.forEach { v -> PostVideoTile(v) { onVideo(storageUrl(v.file)) } }
            post.tracks.forEach { t -> TrackRow(t) { onTrack(t) } }
            post.poll?.let { PollView(it, onVote = { ids -> onVote(it, ids) }, onRetract = { onRetract(it) }) }
            if (post.articleId != null) {
                Column(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable { open.article(post.articleId) }.padding(12.dp),
                ) {
                    Text("Статья", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary)
                    Text(post.articleTitle.orEmpty(), fontWeight = FontWeight.SemiBold)
                    if (!post.articleExcerpt.isNullOrBlank()) Text(post.articleExcerpt, fontSize = 13.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
                }
            }
            post.repostOf?.let { r -> RepostCard(r, onPhoto, onVideo, onVote, onRetract) }
            if (post.repostDeleted) {
                Text("Исходная запись удалена", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            // Счётчики
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Counter(if (post.liked) LineIcons.HeartFilled else LineIcons.Heart, post.likes, active = post.liked, onClick = onLike)
                Counter(LineIcons.Comment, post.comments, onClick = onComments)
                Counter(LineIcons.Share, post.reposts, onClick = onRepost)
                Spacer(Modifier.weight(1f))
                if (post.views > 0) {
                    LineIcon(LineIcons.Views, 18.dp, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(compactCount(post.views), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}

@Composable
private fun Counter(icon: androidx.compose.ui.graphics.vector.ImageVector, count: Int, active: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.clip(RoundedCornerShape(16.dp))
            .background(if (active) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.05f))
            .clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        LineIcon(icon, 20.dp, tint = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
        if (count > 0) Text(compactCount(count), fontSize = 13.sp)
    }
}

/**
 * «Что у вас нового?» — как поле над лентой на сайте: аватар, серое поле, значок фото.
 * Нажатие открывает экран новой записи.
 */
@Composable
fun Composer(me: Me, onCreate: () -> Unit) {
    Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.surfaceContainerLowest, modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.clickable(onClick = onCreate).padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
            Avatar(me.avatar, 40.dp)
            Box(
                Modifier.weight(1f).padding(horizontal = 10.dp).clip(RoundedCornerShape(10.dp))
                    .background(MaterialTheme.colorScheme.surfaceContainerHighest).padding(horizontal = 14.dp, vertical = 11.dp),
            ) { Text("Что у вас нового?", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 15.sp) }
            SiteIcon("add_photo", 26.dp)
        }
    }
}

/** Длинный текст: первые 8 строк и «Показать полностью». */
@Composable
private fun ExpandableText(text: String, mentions: Map<String, Int> = emptyMap()) {
    var expanded by remember { mutableStateOf(false) }
    var overflow by remember { mutableStateOf(false) }
    val open = LocalOpener.current
    val link = MaterialTheme.colorScheme.primary
    val rich = remember(text, mentions, link) { linkify(text, mentions, link, open) }
    Column {
        Text(
            rich,
            fontSize = 15.sp,
            maxLines = if (expanded) Int.MAX_VALUE else 8,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!expanded) overflow = it.hasVisualOverflow },
        )
        if (overflow && !expanded) {
            Text("Показать полностью", color = MaterialTheme.colorScheme.primary, fontSize = 14.sp, modifier = Modifier.clickable { expanded = true }.padding(top = 2.dp))
        }
    }
}

private val TagRegex = Regex("#[\\p{L}\\p{N}_]{1,64}")
private val MentionRegex = Regex("@[^\\s,!?;:()«»\"']{1,64}")

/** #хэштеги и @упоминания — ссылками: тег открывает записи с ним, упоминание — страницу человека. */
fun linkify(text: String, mentions: Map<String, Int>, color: androidx.compose.ui.graphics.Color, open: Opener) =
    androidx.compose.ui.text.buildAnnotatedString {
        append(text)
        val style = androidx.compose.ui.text.TextLinkStyles(androidx.compose.ui.text.SpanStyle(color = color))
        TagRegex.findAll(text).forEach { m ->
            val tag = m.value.drop(1)
            addLink(androidx.compose.ui.text.LinkAnnotation.Clickable("tag:$tag", style) { open.tag(tag) }, m.range.first, m.range.last + 1)
        }
        MentionRegex.findAll(text).forEach { m ->
            val login = m.value.drop(1).trimEnd('.')
            val id = mentions[login.lowercase()] ?: return@forEach
            addLink(androidx.compose.ui.text.LinkAnnotation.Clickable("user:$id", style) { open.profile(id) }, m.range.first, m.range.first + 1 + login.length)
        }
    }

/** Фото записи плиткой во всю ширину карточки (раскладка как в сообщениях). */
@Composable
private fun PostAlbum(images: List<PostImage>, onOpen: (List<String>, Int) -> Unit) {
    val full = images.map { imageUrl(it.medium) }
    val shape = RoundedCornerShape(12.dp)
    if (images.size == 1) {
        val a = images[0]
        val ratio = if (a.width > 0 && a.height > 0) (a.width.toFloat() / a.height).coerceIn(0.7f, 1.8f) else 1.2f
        AsyncImage(
            model = full[0],
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.fillMaxWidth().aspectRatio(ratio).clip(shape)
                .background(MaterialTheme.colorScheme.surfaceVariant).clickable { onOpen(full, 0) },
        )
        return
    }
    val spans = images.indices.map { albumSpan(images.size, it) }
    val rows = mutableListOf<List<Int>>()
    var current = mutableListOf<Int>()
    var sum = 0
    spans.forEachIndexed { i, s ->
        current.add(i); sum += s
        if (sum >= 6) { rows.add(current); current = mutableListOf(); sum = 0 }
    }
    if (current.isNotEmpty()) rows.add(current)
    Column(Modifier.fillMaxWidth().clip(shape), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        rows.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                row.forEach { i ->
                    AsyncImage(
                        model = imageUrl(images[i].small.ifBlank { images[i].medium }),
                        contentDescription = null,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.weight(spans[i].toFloat()).aspectRatio(if (spans[i] == 6) 1.6f else 1f)
                            .background(MaterialTheme.colorScheme.surfaceVariant).clickable { onOpen(full, i) },
                    )
                }
            }
        }
    }
}

@Composable
private fun PostVideoTile(v: PostVideo, onClick: () -> Unit) {
    Box(
        Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(12.dp))
            .background(Color(0xFF1B1B1B)).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(Modifier.size(56.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.55f)), contentAlignment = Alignment.Center) {
            LineIcon(LineIcons.Play, 24.dp, tint = Color.White)
        }
        if (v.title.isNotBlank()) {
            Text(
                v.title,
                color = Color.White.copy(alpha = 0.85f),
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.align(Alignment.BottomStart).padding(10.dp),
            )
        }
    }
}

@Composable
private fun TrackRow(t: PostTrack, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.05f))
            .clickable(onClick = onClick).padding(8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            Modifier.size(38.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.15f)),
            contentAlignment = Alignment.Center,
        ) { SiteIcon("music", 20.dp) }
        Column(Modifier.weight(1f)) {
            Text(t.title.ifBlank { "Без названия" }, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
            if (t.artist.isNotBlank()) Text(t.artist, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** Карточка исходного поста внутри репоста. */
@Composable
private fun RepostCard(
    r: RepostModel,
    onPhoto: (List<String>, Int) -> Unit,
    onVideo: (String) -> Unit,
    onVote: (PollModel, List<Int>) -> Unit,
    onRetract: (PollModel) -> Unit,
) {
    Row(Modifier.fillMaxWidth()) {
        Box(Modifier.width(3.dp).fillMaxHeight().background(MaterialTheme.colorScheme.primary.copy(alpha = 0.5f)))
        Column(Modifier.padding(start = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Avatar(r.author?.avatar.orEmpty(), 28.dp)
                Text(r.author?.login ?: "Удалённый пользователь", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                Text(shortTime(r.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (r.text.isNotBlank()) ExpandableText(r.text)
            if (r.images.isNotEmpty()) PostAlbum(r.images, onPhoto)
            r.videos.forEach { v -> PostVideoTile(v) { onVideo(storageUrl(v.file)) } }
            r.poll?.let { PollView(it, onVote = { ids -> onVote(it, ids) }, onRetract = { onRetract(it) }) }
        }
    }
}

/**
 * Опрос: до голосования — варианты (один или несколько), после — итоги полосками с процентами.
 * Голос можно отменить, пока опрос не закрыт.
 */
@Composable
fun PollView(poll: PollModel, onVote: (List<Int>) -> Unit, onRetract: () -> Unit) {
    val chosen = remember(poll.id, poll.myVotes) { mutableStateListOf<Int>() }
    var votersOf by remember { mutableStateOf<PollOptionModel?>(null) }
    votersOf?.let { o -> PollVotersDialog(o) { votersOf = null } }
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.04f)).padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(poll.question, fontWeight = FontWeight.SemiBold)
        val total = poll.options.sumOf { it.votes }.coerceAtLeast(1)
        poll.options.forEach { o ->
            if (poll.showResults) {
                val share = o.votes.toFloat() / total
                val mine = o.id in poll.myVotes
                // В открытом опросе по нажатию — кто выбрал вариант
                Box(
                    Modifier.fillMaxWidth().heightIn(min = 36.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable(enabled = !poll.anonymous && o.votes > 0) { votersOf = o },
                ) {
                    Box(
                        Modifier.fillMaxWidth(share).height(36.dp)
                            .background(MaterialTheme.colorScheme.primary.copy(alpha = if (mine) 0.35f else 0.18f)),
                    )
                    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp)) {
                        Text((if (mine) "✓ " else "") + o.text, modifier = Modifier.weight(1f), fontSize = 14.sp)
                        Text("${(share * 100).toInt()}%", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            } else {
                val picked = o.id in chosen
                Row(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                        .background(if (picked) MaterialTheme.colorScheme.primary.copy(alpha = 0.18f) else MaterialTheme.colorScheme.surfaceVariant)
                        .clickable {
                            if (poll.multiple) {
                                if (picked) chosen.remove(o.id) else chosen.add(o.id)
                            } else {
                                onVote(listOf(o.id)) // один ответ — голос сразу
                            }
                        }
                        .padding(horizontal = 10.dp, vertical = 10.dp),
                ) {
                    Text((if (poll.multiple) (if (picked) "☑ " else "☐ ") else "○ ") + o.text, fontSize = 14.sp)
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            val info = buildString {
                append("${poll.votersCount} ${votersWord(poll.votersCount)}")
                if (poll.anonymous) append(" · анонимно")
                if (poll.closed) append(" · завершён")
            }
            Text(info, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            when {
                !poll.showResults && poll.multiple && chosen.isNotEmpty() ->
                    TextButton(onClick = { onVote(chosen.toList()) }) { Text("Голосовать") }
                poll.myVotes.isNotEmpty() && !poll.closed ->
                    TextButton(onClick = onRetract) { Text("Отменить голос") }
            }
        }
    }
}

@Composable
private fun PollVotersDialog(option: PollOptionModel, onClose: () -> Unit) {
    var voters by remember { mutableStateOf<List<ru.anidale.app.graphql.fragment.OwnerFields>?>(null) }
    val open = LocalOpener.current
    LaunchedEffect(option.id) {
        voters = apollo.query(ru.anidale.app.graphql.PollVotersQuery(option.id, com.apollographql.apollo.api.Optional.present(200), com.apollographql.apollo.api.Optional.present(0)))
            .execute().data?.pollVoters?.map { it.ownerFields } ?: emptyList()
    }
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(option.text, maxLines = 2) },
        text = {
            val list = voters
            if (list == null) CircularProgressIndicator()
            else androidx.compose.foundation.lazy.LazyColumn(Modifier.heightIn(max = 420.dp)) {
                items(list.size) { i ->
                    val u = list[i]
                    Row(
                        Modifier.fillMaxWidth().clickable { onClose(); u.id?.let(open.profile) }.padding(vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Avatar(u.avatar.orEmpty(), 32.dp)
                        Text(u.login.orEmpty(), modifier = Modifier.padding(start = 10.dp))
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onClose) { Text("Закрыть") } },
    )
}

/** «1 голос», «3 голоса», «5 голосов». */
fun votersWord(n: Int): String {
    val m100 = n % 100
    val m10 = n % 10
    return when {
        m100 in 11..14 -> "голосов"
        m10 == 1 -> "голос"
        m10 in 2..4 -> "голоса"
        else -> "голосов"
    }
}
