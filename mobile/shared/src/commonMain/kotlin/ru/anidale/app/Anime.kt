package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import coil3.compose.AsyncImage
import kotlinx.datetime.TimeZone
import kotlinx.datetime.toLocalDateTime
import ru.anidale.app.graphql.fragment.AnimeCard
import ru.anidale.app.graphql.fragment.AnimeEpisodeFields
import ru.anidale.app.graphql.fragment.AnimeProgressFields
import kotlin.time.Clock
import kotlin.time.Instant

/**
 * Плеер серии: HLS-варианты по силам телефона и запасной mp4, старт с сохранённой позиции,
 * кнопка «Пропустить» на опенинге и эндинге. onProgress — позиция и длительность в секундах.
 */
@Composable
expect fun EpisodePlayer(
    hls: String,
    video: String,
    startAt: Double,
    marks: List<Pair<Double, Double>>,
    modifier: Modifier = Modifier,
    /** Внешнее управление (совместный просмотр); null — обычный плеер. */
    control: PlayerControl? = null,
    onProgress: (position: Double, duration: Double, ended: Boolean) -> Unit,
)

private val Months = listOf("января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря")

/** «12 мая, 14:00»; сегодня — «сегодня, 14:00». */
fun dayTime(ms: Long): String {
    val zone = TimeZone.currentSystemDefault()
    val t = Instant.fromEpochMilliseconds(ms).toLocalDateTime(zone)
    val now = Clock.System.now().toLocalDateTime(zone)
    val time = "${t.hour.toString().padStart(2, '0')}:${t.minute.toString().padStart(2, '0')}"
    val day = if (t.date == now.date) "сегодня" else "${t.day} ${Months[t.month.ordinal]}" + if (t.year != now.year) " ${t.year}" else ""
    return "$day, $time"
}

/** 1:23:45 или 23:45. */
fun mediaTime(seconds: Double): String {
    val s = seconds.toInt().coerceAtLeast(0)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = (s % 60).toString().padStart(2, '0')
    return if (h > 0) "$h:${m.toString().padStart(2, '0')}:$sec" else "$m:$sec"
}

/** «1 оценка», «3 оценки», «5 оценок». */
fun scoresWord(n: Int): String {
    val m10 = n % 10
    val m100 = n % 100
    return when {
        m10 == 1 && m100 != 11 -> "оценка"
        m10 in 2..4 && m100 !in 12..14 -> "оценки"
        else -> "оценок"
    }
}

fun episodesWord(n: Int): String {
    val m10 = n % 10
    val m100 = n % 100
    return when {
        m10 == 1 && m100 != 11 -> "серия"
        m10 in 2..4 && m100 !in 12..14 -> "серии"
        else -> "серий"
    }
}

private fun cardMeta(c: AnimeCard) = listOf(c.year.toString(), c.type, c.ageRating).filter { it.isNotBlank() }.joinToString(" • ")

// ---------- Общие куски ----------

/** Оценка из источника одним знаком после запятой: 8.1. */
private fun scoreText(score: Double): String {
    val t = kotlin.math.round(score * 10).toInt()
    return "${t / 10}.${t % 10}"
}

/** Оценка на постере, как на сайте: звезда и число на тёмной подложке. */
@Composable
private fun ScoreBadge(score: Double, modifier: Modifier = Modifier) {
    Text(
        "★ ${scoreText(score)}",
        fontSize = 11.sp,
        fontWeight = FontWeight.Bold,
        color = Color.White,
        modifier = modifier.padding(6.dp).clip(RoundedCornerShape(6.dp)).background(Color.Black.copy(alpha = 0.65f)).padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

/** Картинка с заглушкой-буквой, пока постера нет. */
@Composable
internal fun Poster(path: String?, title: String, modifier: Modifier, width: Int = 480) {
    Box(modifier.clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant), contentAlignment = Alignment.Center) {
        val url = animeImage(path, width)
        // Внешний постер (Shikimori, AniList) может не загрузиться — тогда, как на сайте, заглушка с буквой
        var failed by remember(url) { mutableStateOf(false) }
        if (url != null && !failed) AsyncImage(url, title, Modifier.fillMaxSize(), contentScale = ContentScale.Crop, onError = { failed = true })
        else Text(title.take(1).uppercase(), fontSize = 28.sp, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Карточка релиза: постер 2:3, статус на постере, название и год • тип • возраст. */
@Composable
fun ReleaseCard(c: AnimeCard, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Column(modifier.clickable(onClick = onClick)) {
        Box {
            Poster(c.poster, c.title, Modifier.fillMaxWidth().aspectRatio(2f / 3f))
            if (c.score > 0) ScoreBadge(c.score, Modifier.align(Alignment.BottomStart))
            AnimeStatusLabel[c.status]?.let {
                Text(
                    it,
                    fontSize = 11.sp,
                    color = Color.White,
                    modifier = Modifier.padding(6.dp).clip(RoundedCornerShape(6.dp)).background(Color.Black.copy(alpha = 0.6f)).padding(horizontal = 6.dp, vertical = 2.dp),
                )
            }
            if (c.episodesCount > 0) {
                Text(
                    "${c.episodesCount} эп.",
                    fontSize = 11.sp,
                    color = Color.White,
                    modifier = Modifier.align(Alignment.BottomEnd).padding(6.dp).clip(RoundedCornerShape(6.dp)).background(Color.Black.copy(alpha = 0.6f)).padding(horizontal = 6.dp, vertical = 2.dp),
                )
            }
        }
        Text(c.title, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp))
        Text(cardMeta(c), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
    }
}

@Composable
private fun SectionTitle(text: String, action: String? = null, onAction: () -> Unit = {}) {
    Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 18.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(text, fontWeight = FontWeight.Bold, fontSize = 19.sp, modifier = Modifier.weight(1f))
        if (action != null) TextButton(onClick = onAction) { Text(action) }
    }
}

@Composable
private fun Centered(text: String, modifier: Modifier = Modifier) =
    Box(modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) {
        Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }

@Composable
private fun BackButton(onBack: () -> Unit) = IconButton(onClick = onBack) { BackArrow() }

// ---------- Главная аниме (вкладка) ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnimeScreen(
    me: Me,
    onRelease: (Int) -> Unit,
    onCatalog: (CatalogFilter) -> Unit,
    onWatch: (releaseId: Int, episodeId: Int?) -> Unit,
    onLists: () -> Unit,
    onSchedule: () -> Unit = {},
    onBack: (() -> Unit)? = null,
) {
    val vm: AnimeHomeViewModel = viewModel { AnimeHomeViewModel() }
    val s by vm.state.collectAsStateWithLifecycle()
    // Просмотр выключен — серия ведёт на страницу релиза с «Где смотреть», как на сайте
    val openEpisode: (Int, Int) -> Unit = { rel, ep -> if (s.playback) onWatch(rel, ep) else onRelease(rel) }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { if (onBack != null) IconButton(onClick = onBack) { BackArrow() } },
                title = { Text("Аниме", fontWeight = FontWeight.Bold) },
                actions = {
                    TextButton(onClick = onLists) { Text("Мои списки") }
                    IconButton(onClick = { onCatalog(CatalogFilter()) }) { SiteIcon("search") }
                },
            )
        },
    ) { padding ->
        val home = s.home
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 24.dp)) {
            item {
                OutlinedButton(
                    onClick = { onCatalog(CatalogFilter()) },
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp),
                    shape = RoundedCornerShape(12.dp),
                ) { SiteIcon("search", 20.dp)
                    Text("  Поиск по каталогу", modifier = Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant) }
            }
            when {
                s.loading -> item { Box(Modifier.fillMaxWidth().padding(40.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                home == null -> item { Centered(s.error ?: "Не удалось загрузить") }
                else -> {
                    if (s.continueWatching.isNotEmpty()) {
                        item { SectionTitle("Продолжить просмотр") }
                        item {
                            LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(s.continueWatching, key = { it.release.id }) { p -> ContinueCard(p) { onWatch(p.release.id, p.episode.id) } }
                            }
                        }
                    }
                    if (home.newEpisodes.isNotEmpty()) {
                        item { SectionTitle("Новые серии", "Каталог") { onCatalog(CatalogFilter()) } }
                        item {
                            LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(home.newEpisodes, key = { it.id }) { e ->
                                    Column(Modifier.width(220.dp).clickable { openEpisode(e.release.id, e.id) }) {
                                        Poster(e.preview.ifBlank { e.release.preview.ifBlank { e.release.poster } }, e.release.title, Modifier.fillMaxWidth().aspectRatio(16f / 9f), 960)
                                        Text(e.release.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp))
                                        Text(
                                            "Эпизод ${e.number}" + (if (e.duration.isNotBlank()) " • ${e.duration}" else ""),
                                            fontSize = 12.sp,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                }
                            }
                        }
                    }
                    if (home.schedule.isNotEmpty()) {
                        item { SectionTitle("Расписание", "Вся неделя", onSchedule) }
                        items(home.schedule, key = { "s" + it.id }) { e ->
                            Row(
                                Modifier.fillMaxWidth().clickable { onRelease(e.release.id) }.padding(horizontal = 16.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Poster(e.release.poster, e.release.title, Modifier.width(44.dp).aspectRatio(2f / 3f))
                                Column(Modifier.weight(1f).padding(start = 12.dp)) {
                                    Text(e.release.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    Text("Эпизод ${e.episodeNumber}", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                Text(dayTime(e.airAt), fontSize = 13.sp, color = MaterialTheme.colorScheme.primary)
                            }
                        }
                    }
                    if (home.genres.isNotEmpty()) {
                        item { SectionTitle("Жанры") }
                        item {
                            LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(home.genres, key = { it.id }) { g ->
                                    Tile(g.poster, g.name, "${g.releasesCount}") { onCatalog(CatalogFilter(genreId = g.id, genreName = g.name)) }
                                }
                            }
                        }
                    }
                    if (home.franchises.isNotEmpty()) {
                        item { SectionTitle("Франшизы") }
                        item {
                            LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(home.franchises, key = { it.name }) { f ->
                                    val years = if (f.firstYear == f.lastYear) "${f.firstYear}" else "${f.firstYear}–${f.lastYear}"
                                    Tile(f.poster, f.name, "$years • ${f.releasesCount} рел.") { onCatalog(CatalogFilter(franchise = f.name)) }
                                }
                            }
                        }
                    }
                    if (home.newEpisodes.isEmpty() && home.schedule.isEmpty() && home.genres.isEmpty()) {
                        item { Centered("Каталог пока пуст — релизы появятся здесь") }
                    }
                }
            }
        }
    }
}

@Composable
private fun ContinueCard(p: AnimeProgressFields, onClick: () -> Unit) {
    Column(Modifier.width(220.dp).clickable(onClick = onClick)) {
        Box {
            Poster(p.episode.preview.ifBlank { p.release.preview.ifBlank { p.release.poster } }, p.release.title, Modifier.fillMaxWidth().aspectRatio(16f / 9f), 960)
            if (p.duration > 0) {
                LinearProgressIndicator(
                    progress = { if (p.completed) 1f else (p.position / p.duration).toFloat().coerceIn(0f, 1f) },
                    modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(4.dp),
                    drawStopIndicator = {},
                )
            }
        }
        Text(p.release.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp))
        Text(
            "Эпизод ${p.episode.number} • " + if (p.completed) "просмотрено" else "${mediaTime(p.position)} из ${mediaTime(p.duration)}",
            fontSize = 12.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/** Плитка жанра или франшизы: постер, затемнение, подпись. */
@Composable
private fun Tile(poster: String, title: String, sub: String, onClick: () -> Unit) {
    Box(Modifier.width(150.dp).height(96.dp).clip(RoundedCornerShape(12.dp)).clickable(onClick = onClick)) {
        Poster(poster, title, Modifier.fillMaxSize())
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = 0.75f)))))
        Column(Modifier.align(Alignment.BottomStart).padding(10.dp)) {
            Text(title, color = Color.White, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(sub, color = Color.White.copy(alpha = 0.8f), fontSize = 12.sp)
        }
    }
}

// ---------- Каталог ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnimeCatalogScreen(start: CatalogFilter, onBack: () -> Unit, onRelease: (Int) -> Unit) {
    val vm: AnimeCatalogViewModel = viewModel(key = "catalog-$start") { AnimeCatalogViewModel(start) }
    val s by vm.state.collectAsStateWithLifecycle()
    val f = s.filter
    val grid = rememberLazyGridState()
    val nearEnd by remember { derivedStateOf { (grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= grid.layoutInfo.totalItemsCount - 6 } }
    LaunchedEffect(nearEnd, s.items.size) { if (nearEnd && s.items.isNotEmpty()) vm.loadMore() }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { BackButton(onBack) },
                title = {
                    SiteField(
                        value = f.search,
                        onValueChange = { vm.setFilter(f.copy(search = it)) },
                        placeholder = { Text("Поиск по названию…") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().padding(end = 12.dp),
                    )
                },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                FilterMenu("Сортировка", if (f.sort == "title") "По названию" else "Сначала новые", listOf("new" to "Сначала новые", "title" to "По названию"), allowClear = false) {
                    vm.setFilter(f.copy(sort = it ?: "new"))
                }
                FilterMenu("Жанр", f.genreName, s.genres.map { it.first.toString() to it.second }) { v ->
                    vm.setFilter(f.copy(genreId = v?.toInt(), genreName = s.genres.firstOrNull { it.first.toString() == v }?.second))
                }
                FilterMenu("Год", f.year?.toString(), s.years.map { it.toString() to it.toString() }) { vm.setFilter(f.copy(year = it?.toInt())) }
                FilterMenu("Тип", f.type, s.types.map { it to it }) { vm.setFilter(f.copy(type = it)) }
                FilterMenu("Статус", f.status?.let { AnimeStatusLabel[it] }, AnimeStatusLabel.toList()) { vm.setFilter(f.copy(status = it)) }
                if (f.franchise != null) {
                    FilterChip(selected = true, onClick = { vm.setFilter(f.copy(franchise = null)) }, label = { Text("${f.franchise}  ✕") })
                }
            }
            if (!s.loading) {
                Text(
                    if (s.total > 0) "Найдено: ${s.total}" else "",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
            }
            when {
                s.loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                s.items.isEmpty() -> Centered(s.error ?: "Ничего не нашлось")
                else -> LazyVerticalGrid(
                    columns = GridCells.Adaptive(110.dp),
                    state = grid,
                    contentPadding = PaddingValues(12.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                    modifier = Modifier.fillMaxSize(),
                ) {
                    items(s.items, key = { it.id }) { c -> ReleaseCard(c) { onRelease(c.id) } }
                    if (s.loadingMore) {
                        item(span = { GridItemSpan(maxLineSpan) }) {
                            Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(26.dp)) }
                        }
                    }
                }
            }
        }
    }
}

/** Кнопка-фильтр с выпадающим списком; allowClear — пункт «Любой». */
@Composable
private fun FilterMenu(title: String, value: String?, options: List<Pair<String, String>>, allowClear: Boolean = true, onPick: (String?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        FilterChip(selected = value != null && allowClear, onClick = { open = true }, label = { Text((value ?: title) + "  ▾") })
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            if (allowClear) DropdownMenuItem(text = { Text("Любой") }, onClick = { onPick(null); open = false })
            options.forEach { (v, label) -> DropdownMenuItem(text = { Text(label) }, onClick = { onPick(v); open = false }) }
        }
    }
}

// ---------- Страница релиза ----------

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun ReleaseScreen(id: Int, onBack: () -> Unit, onWatch: (releaseId: Int, episodeId: Int?) -> Unit, onRelease: (Int) -> Unit, onGenre: (CatalogFilter) -> Unit) {
    val vm: ReleaseViewModel = viewModel(key = "release-$id") { ReleaseViewModel(id) }
    val s by vm.state.collectAsStateWithLifecycle()
    val uri = LocalUriHandler.current
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(s.notice) { s.notice?.let { snack.showSnackbar(it); vm.noticeShown() } }

    Scaffold(
        topBar = { TopAppBar(navigationIcon = { BackButton(onBack) }, title = { Text(s.release?.animeCard?.title ?: "", maxLines = 1, overflow = TextOverflow.Ellipsis) }) },
        snackbarHost = { SnackbarHost(snack) },
    ) { padding ->
        val rel = s.release
        if (rel == null) {
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
                if (s.loading) CircularProgressIndicator() else Text(s.error ?: "Релиз не найден", color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            return@Scaffold
        }
        val c = rel.animeCard
        val episodes = remember(rel) { rel.episodes.map { it.animeEpisodeFields }.sortedBy { it.number } }
        val progress = s.progress
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 32.dp)) {
            item {
                Row(Modifier.padding(16.dp)) {
                    Box {
                        Poster(c.poster, c.title, Modifier.width(130.dp).aspectRatio(2f / 3f), 960)
                        AnimeStatusLabel[c.status]?.let {
                            Text(
                                it,
                                fontSize = 11.sp,
                                color = Color.White,
                                modifier = Modifier.padding(6.dp).clip(RoundedCornerShape(6.dp)).background(Color.Black.copy(alpha = 0.6f)).padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        }
                    }
                    Column(Modifier.padding(start = 14.dp).weight(1f)) {
                        Text(c.title, fontWeight = FontWeight.Bold, fontSize = 20.sp)
                        if (c.originalTitle.isNotBlank()) Text(c.originalTitle, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(8.dp))
                        Text(
                            listOf(c.year.toString(), c.season, c.type, c.ageRating).filter { it.isNotBlank() }.joinToString(" • ") +
                                if (c.episodesCount > 0) " • ${c.episodesCount} ${episodesWord(c.episodesCount)}" else "",
                            fontSize = 13.sp,
                        )
                        if (c.score > 0) {
                            Text(
                                "★ ${scoreText(c.score)}" + if (rel.source.isNotBlank()) " на ${rel.source}" else "",
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold,
                                modifier = Modifier.padding(top = 4.dp),
                            )
                        }
                        if (rel.rating.votes > 0) {
                            Text("★ ${rel.rating.average} · ${rel.rating.votes} ${scoresWord(rel.rating.votes)}", fontSize = 13.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 4.dp))
                        }
                    }
                }
            }
            if (c.genres.isNotEmpty()) {
                item {
                    FlowRow(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        c.genres.forEach { g -> AssistChip(onClick = { onGenre(CatalogFilter(genreId = g.id, genreName = g.name)) }, label = { Text(g.name) }) }
                    }
                }
            }
            // Смотреть / продолжить — если просмотр включён; иначе главные кнопки — «Где смотреть»
            if (s.playback) {
                item {
                    val resume = progress?.takeIf { !it.completed }?.episode
                    val startEp = resume?.id ?: episodes.firstOrNull()?.id
                    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                        Button(onClick = { onWatch(rel.animeCard.id, startEp) }, enabled = episodes.isNotEmpty(), modifier = Modifier.fillMaxWidth()) {
                            Text(
                                when {
                                    episodes.isEmpty() -> "Серий пока нет"
                                    resume != null -> "Продолжить с эпизода ${resume.number}"
                                    else -> "Смотреть"
                                },
                            )
                        }
                        if (progress != null && progress.duration > 0) {
                            Text(
                                if (progress.completed) "Просмотрено" else "${mediaTime(progress.position)} из ${mediaTime(progress.duration)}",
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 4.dp),
                            )
                            LinearProgressIndicator(
                                progress = { if (progress.completed) 1f else (progress.position / progress.duration).toFloat().coerceIn(0f, 1f) },
                                modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
                                drawStopIndicator = {},
                            )
                        }
                    }
                }
            }
            if (rel.watchLinks.isNotEmpty()) {
                item {
                    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                        Text("Где смотреть", fontWeight = FontWeight.Bold, modifier = Modifier.padding(bottom = 6.dp))
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            rel.watchLinks.forEachIndexed { i, l ->
                                if (i == 0 && !s.playback) Button(onClick = { uri.openUri(l.url) }) { Text(l.title + " ↗") }
                                else OutlinedButton(onClick = { uri.openUri(l.url) }) { Text(l.title + " ↗") }
                            }
                        }
                    }
                }
            }
            item { ListControls(s.listStatus, s.score, rel.rating) { st, sc -> vm.setList(st, sc) } }
            if (rel.description.isNotBlank()) {
                item { Text(rel.description, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp), lineHeight = 21.sp) }
            }
            // Откуда описание и постер — как «Данные: Shikimori» на сайте, со ссылкой на источник
            if (rel.source.isNotBlank()) {
                item {
                    Text(
                        "Данные: ${rel.source}" + if (rel.sourceUrl.isNotBlank()) " ↗" else "",
                        fontSize = 13.sp,
                        color = if (rel.sourceUrl.isNotBlank()) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp)
                            .then(if (rel.sourceUrl.isNotBlank()) Modifier.clickable { uri.openUri(rel.sourceUrl) } else Modifier),
                    )
                }
            }
            c.nextEpisode?.let { n ->
                item {
                    Surface(
                        color = MaterialTheme.colorScheme.primaryContainer,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                    ) {
                        Column(Modifier.padding(12.dp)) {
                            Text("Следующая серия", fontSize = 12.sp, color = MaterialTheme.colorScheme.onPrimaryContainer)
                            Text("Эпизод ${n.episodeNumber} — ${dayTime(n.airAt)}", fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onPrimaryContainer)
                        }
                    }
                }
            }
            item { SectionTitle("Серии" + if (c.episodesCount > 0) " · ${c.episodesCount}" else "") }
            if (episodes.isEmpty()) item { Centered("Серий пока нет — они появятся после выхода эпизодов") }
            items(episodes, key = { "e" + it.id }) { e ->
                val active = progress?.episode?.id == e.id
                Row(
                    Modifier.fillMaxWidth()
                        .then(if (s.playback) Modifier.clickable { onWatch(c.id, e.id) } else Modifier)
                        .background(if (active) MaterialTheme.colorScheme.primaryContainer else Color.Transparent)
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(Modifier.size(36.dp).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant), contentAlignment = Alignment.Center) {
                        Text(e.number.toString(), fontWeight = FontWeight.Bold)
                    }
                    Column(Modifier.weight(1f).padding(start = 12.dp)) {
                        Text(e.title.ifBlank { "Эпизод ${e.number}" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(
                            dayTime(e.publishedAt) + (if (e.duration.isNotBlank()) " • ${e.duration}" else "") + (if (s.playback && e.video.isBlank() && e.hls.isBlank()) " • без видео" else ""),
                            fontSize = 12.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (s.playback) LineIcon(LineIcons.Play, 18.dp, tint = MaterialTheme.colorScheme.primary)
                }
            }
            if (rel.similar.isNotEmpty()) {
                item { SectionTitle("Похожее") }
                item {
                    LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        items(rel.similar.map { it.animeCard }, key = { it.id }) { r -> ReleaseCard(r, Modifier.width(120.dp)) { onRelease(r.id) } }
                    }
                }
            }
        }
    }
}

/** Свой список и оценка: статусы (повторное нажатие снимает), звёзды 1–10. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ListControls(status: String, score: Int?, rating: ru.anidale.app.graphql.AnimeReleaseQuery.Rating, onChange: (String, Int?) -> Unit) {
    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            AnimeListStatuses.forEach { (value, label) ->
                val count = when (value) {
                    "watching" -> rating.watching
                    "planned" -> rating.planned
                    "completed" -> rating.completed
                    else -> rating.dropped
                }
                FilterChip(
                    selected = status == value,
                    onClick = { onChange(if (status == value) "" else value, score) },
                    label = { Text(if (count > 0) "$label · $count" else label) },
                )
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp)) {
            Text("Оценка", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(end = 6.dp))
            (1..10).forEach { v ->
                Text(
                    if (score != null && v <= score) "★" else "☆",
                    fontSize = 22.sp,
                    color = if (score != null && v <= score) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outline,
                    modifier = Modifier.clickable { onChange(status, if (score == v) null else v) }.padding(horizontal = 1.dp),
                )
            }
            if (score != null) Text(" $score", fontWeight = FontWeight.Bold)
        }
    }
}

// ---------- Просмотр серии ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WatchScreen(me: Me, releaseId: Int, episodeId: Int?, onBack: () -> Unit, onProfile: (Int) -> Unit, partyCode: String? = null) {
    val vm: WatchViewModel = viewModel(key = "watch-$releaseId-${partyCode.orEmpty()}") { WatchViewModel(releaseId, episodeId, partyCode) }
    val s by vm.state.collectAsStateWithLifecycle()
    var draft by remember { mutableStateOf("") }
    var removeFor by remember { mutableStateOf<EpisodeComment?>(null) }
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(s.notice) { s.notice?.let { snack.showSnackbar(it); vm.noticeShown() } }
    removeFor?.let { c ->
        AlertDialog(
            onDismissRequest = { removeFor = null },
            title = { Text("Удалить комментарий?") },
            confirmButton = { TextButton(onClick = { vm.remove(c); removeFor = null }) { Text("Удалить", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removeFor = null }) { Text("Отмена") } },
        )
    }

    val ep = s.episode
    BoxWithConstraints(Modifier.fillMaxSize()) {
        // Телефон повернули — только плеер на весь экран
        val landscape = maxWidth > maxHeight
        val player: @Composable (Modifier) -> Unit = { m ->
            if (ep != null) {
                key(ep.id) {
                    EpisodePlayer(
                        hls = ep.hls,
                        video = ep.video,
                        startAt = s.startAt,
                        marks = listOf(ep.openingStart to ep.openingEnd, ep.endingStart to ep.endingEnd),
                        modifier = m.background(Color.Black),
                        control = vm.control,
                    ) { pos, dur, ended ->
                        vm.progress(pos, dur, force = ended)
                        if (ended) vm.next()
                    }
                }
            } else {
                Box(m.background(Color.Black))
            }
        }
        if (landscape && ep != null) {
            player(Modifier.fillMaxSize())
            return@BoxWithConstraints
        }
        Scaffold(
            topBar = {
                TopAppBar(
                    navigationIcon = { BackButton(onBack) },
                    title = { Text(s.release?.animeCard?.title ?: "", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            },
            snackbarHost = { SnackbarHost(snack) },
            bottomBar = {
                if (ep != null) {
                    Row(
                        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface).navigationBarsPadding().imePadding().padding(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SiteField(
                            value = draft,
                            onValueChange = { draft = it },
                            placeholder = { Text("Комментарий к серии") },
                            maxLines = 4,
                            shape = RoundedCornerShape(20.dp),
                            modifier = Modifier.weight(1f),
                        )
                        TextButton(onClick = { vm.send(draft) { draft = "" } }, enabled = draft.isNotBlank() && !s.sending) { Text("Отпр.") }
                    }
                }
            },
        ) { padding ->
            if (s.release == null || ep == null) {
                Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
                    if (s.loading) CircularProgressIndicator() else Text(s.error ?: "Серий пока нет", color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                return@Scaffold
            }
            val comments = rememberLazyListStateCompat()
            LazyColumn(Modifier.fillMaxSize().padding(padding), state = comments) {
                item { player(Modifier.fillMaxWidth().aspectRatio(16f / 9f)) }
                item {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        TextButton(onClick = vm::previous, enabled = s.index > 0) { Text("‹ Пред.") }
                        Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                            Text("Эпизод ${ep.number}", fontWeight = FontWeight.Bold)
                            if (ep.title.isNotBlank()) Text(ep.title, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        TextButton(onClick = vm::next, enabled = s.index < s.episodes.size - 1) { Text("След. ›") }
                    }
                }
                item {
                    LazyRow(contentPadding = PaddingValues(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        items(s.episodes, key = { it.id }) { e ->
                            FilterChip(selected = e.id == ep.id, onClick = { vm.select(e) }, label = { Text(e.number.toString()) })
                        }
                    }
                }
                item {
                    WatchPartyPanel(
                        party = s.party,
                        myId = me.id,
                        inviteLink = s.party?.let { p -> "$SITE_URL/watch/$releaseId?episode=${p.episodeId}&party=${p.code}" }.orEmpty(),
                        busy = s.partyBusy,
                        onCreate = vm::createParty,
                        onJoin = vm::join,
                        onLeave = vm::leaveParty,
                    )
                }
                if (ep.description.isNotBlank()) item { Text(ep.description, modifier = Modifier.padding(16.dp), fontSize = 14.sp) }
                item { SectionTitle("Комментарии" + if (ep.commentsCount > 0) " · ${ep.commentsCount}" else "") }
                if (s.comments.isEmpty() && !s.commentsLoading) item { Centered("Пока никто не написал — будьте первым") }
                items(s.comments, key = { "c" + it.id }) { c ->
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
                        Box(Modifier.clickable { onProfile(c.authorId) }) { Avatar(c.avatar, 36.dp) }
                        Column(Modifier.weight(1f).padding(start = 10.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(c.login, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, modifier = Modifier.clickable { onProfile(c.authorId) })
                                Text("  " + dayTime(c.date), fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                                if (c.authorId == me.id || me.isAdmin) {
                                    Text("✕", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.clickable { removeFor = c }.padding(4.dp))
                                }
                            }
                            Text(c.text, fontSize = 14.sp)
                        }
                    }
                }
                if (s.commentsLoading) item { Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(24.dp)) } }
                else if (!s.commentsEnd && s.comments.isNotEmpty()) item {
                    TextButton(onClick = vm::loadMoreComments, modifier = Modifier.fillMaxWidth()) { Text("Показать ещё") }
                }
            }
        }
    }
}

@Composable
private fun rememberLazyListStateCompat() = androidx.compose.foundation.lazy.rememberLazyListState()

// ---------- Списки ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnimeListsScreen(userId: Int, onBack: () -> Unit, onRelease: (Int) -> Unit) {
    val vm: AnimeListsViewModel = viewModel(key = "lists-$userId") { AnimeListsViewModel(userId) }
    val s by vm.state.collectAsStateWithLifecycle()
    Scaffold(topBar = { TopAppBar(navigationIcon = { BackButton(onBack) }, title = { Text("Списки аниме", fontWeight = FontWeight.Bold) }) }) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            PrimaryScrollableTabRow(selectedTabIndex = AnimeListStatuses.indexOfFirst { it.first == s.status }.coerceAtLeast(0), edgePadding = 8.dp) {
                AnimeListStatuses.forEach { (value, label) ->
                    val n = s.counts[value] ?: 0
                    Tab(selected = s.status == value, onClick = { vm.open(value) }, text = { Text(if (n > 0) "$label $n" else label) })
                }
            }
            when {
                s.loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                s.items.isEmpty() -> Centered("Здесь пока пусто — добавляйте релизы со страницы аниме")
                else -> LazyVerticalGrid(
                    columns = GridCells.Adaptive(110.dp),
                    contentPadding = PaddingValues(12.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    items(s.items, key = { it.first.id }) { (c, score) ->
                        Box {
                            ReleaseCard(c) { onRelease(c.id) }
                            if (score != null) {
                                Text(
                                    "★ $score",
                                    fontSize = 11.sp,
                                    color = Color.White,
                                    modifier = Modifier.align(Alignment.TopEnd).padding(6.dp).clip(RoundedCornerShape(6.dp)).background(MaterialTheme.colorScheme.primary).padding(horizontal = 6.dp, vertical = 2.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
