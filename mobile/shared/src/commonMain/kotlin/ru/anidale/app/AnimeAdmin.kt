package ru.anidale.app

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.datetime.LocalDateTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.toInstant
import kotlinx.datetime.toLocalDateTime
import ru.anidale.app.graphql.AdminEpisodesQuery
import ru.anidale.app.graphql.AdminGenresQuery
import ru.anidale.app.graphql.AdminReleasesQuery
import ru.anidale.app.graphql.AdminScheduleQuery
import ru.anidale.app.graphql.DeleteAnimeEpisodeMutation
import ru.anidale.app.graphql.DeleteAnimeGenreMutation
import ru.anidale.app.graphql.DeleteAnimeReleaseMutation
import ru.anidale.app.graphql.DeleteAnimeScheduleMutation
import ru.anidale.app.graphql.DetectAnimeMarksMutation
import ru.anidale.app.graphql.SaveAnimeEpisodeMutation
import ru.anidale.app.graphql.SaveAnimeReleaseMutation
import ru.anidale.app.graphql.SaveAnimeScheduleMutation
import ru.anidale.app.graphql.SaveEpisodeMarksMutation
import ru.anidale.app.graphql.SaveWatchLinksMutation
import ru.anidale.app.graphql.fragment.AdminEpisode
import ru.anidale.app.graphql.fragment.AdminRelease
import ru.anidale.app.graphql.type.AnimeEpisodeInput
import ru.anidale.app.graphql.type.AnimeEpisodeMarksInput
import ru.anidale.app.graphql.type.AnimeReleaseInput
import ru.anidale.app.graphql.type.AnimeScheduleInput
import ru.anidale.app.graphql.type.AnimeWatchLinkInput
import kotlin.time.Clock
import kotlin.time.Instant

private val Seasons = listOf("Зима", "Весна", "Лето", "Осень")
private val Types = listOf("ТВ", "ONA", "OVA", "Фильм")
private val Ages = listOf("0+", "6+", "12+", "16+", "18+")
private val Statuses = listOf("ongoing" to "Выходит", "completed" to "Завершён", "announced" to "Анонсирован")

private fun two(n: Int) = n.toString().padStart(2, '0')

/** «05.03.2026 18:30» по местному времени. */
fun formatLocal(ms: Long): String {
    val t = Instant.fromEpochMilliseconds(ms).toLocalDateTime(TimeZone.currentSystemDefault())
    return "${two(t.day)}.${two(t.month.ordinal + 1)}.${t.year} ${two(t.hour)}:${two(t.minute)}"
}

/** Разбор «ДД.ММ.ГГГГ ЧЧ:ММ»; null — неверный формат. */
fun parseLocal(text: String): Long? = runCatching {
    val m = Regex("""^\s*(\d{1,2})\.(\d{1,2})\.(\d{4})\s+(\d{1,2}):(\d{2})\s*$""").find(text) ?: return null
    val (d, mo, y, h, mi) = m.destructured
    LocalDateTime(y.toInt(), mo.toInt(), d.toInt(), h.toInt(), mi.toInt()).toInstant(TimeZone.currentSystemDefault()).toEpochMilliseconds()
}.getOrNull()

/** «1:30» или «90» → секунды; пусто — 0. */
private fun parseSeconds(text: String): Double? {
    val t = text.trim()
    if (t.isEmpty()) return 0.0
    val parts = t.split(':')
    return runCatching { parts.fold(0.0) { acc, p -> acc * 60 + p.toDouble() } }.getOrNull()
}

@Composable
private fun Back(onBack: () -> Unit) = IconButton(onClick = onBack) { BackArrow() }

@Composable
private fun Choice(label: String, value: String, options: List<Pair<String, String>>, onPick: (String) -> Unit) {
    Column {
        Text(label, fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            options.forEach { (v, l) -> FilterChip(selected = value == v, onClick = { onPick(v) }, label = { Text(l) }) }
        }
    }
}


// ---------- Главная админки ----------

private enum class AdminTab(val title: String) { Releases("Релизы"), Schedule("Расписание"), Genres("Жанры") }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnimeAdminScreen(onBack: () -> Unit, onRelease: (Int?) -> Unit, onReports: () -> Unit) {
    var tab by rememberSaveable { mutableStateOf(AdminTab.Releases) }
    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text("Админка аниме", fontWeight = FontWeight.Bold) },
                actions = { TextButton(onClick = onReports) { Text("Жалобы") } },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            PrimaryTabRow(selectedTabIndex = tab.ordinal) {
                AdminTab.entries.forEach { t -> Tab(selected = tab == t, onClick = { tab = t }, text = { Text(t.title) }) }
            }
            when (tab) {
                AdminTab.Releases -> ReleasesTab(onRelease)
                AdminTab.Schedule -> ScheduleTab()
                AdminTab.Genres -> GenresTab()
            }
        }
    }
}

@Composable
private fun ReleasesTab(onRelease: (Int?) -> Unit) {
    var search by rememberSaveable { mutableStateOf("") }
    var list by remember { mutableStateOf<List<AdminRelease>?>(null) }
    LaunchedEffect(search) {
        if (search.isNotBlank()) delay(300)
        list = apollo.query(AdminReleasesQuery(Optional.presentIfNotNull(search.trim().ifBlank { null }), Optional.present(200), Optional.present(0)))
            .execute().data?.adminAnimeReleases?.map { it.adminRelease } ?: emptyList()
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp)) {
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(search, { search = it }, placeholder = { Text("Поиск релизов") }, singleLine = true, modifier = Modifier.weight(1f))
                Button(onClick = { onRelease(null) }, modifier = Modifier.padding(start = 8.dp)) { Text("Релиз") }
            }
        }
        val l = list
        when {
            l == null -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
            l.isEmpty() -> item { Text("Релизов нет", modifier = Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant) }
            else -> items(l, key = { it.animeCard.id }) { r ->
                val c = r.animeCard
                Row(Modifier.fillMaxWidth().clickable { onRelease(c.id) }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.width(48.dp).aspectRatio(2f / 3f).clip(RoundedCornerShape(6.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
                        animeImage(c.poster)?.let { AsyncImage(it, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
                    }
                    Column(Modifier.weight(1f).padding(start = 12.dp)) {
                        Text(c.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(
                            "${c.year} • ${c.type} • ${c.episodesCount} ${episodesWord(c.episodesCount)}" + if (!r.isPublished) " • черновик" else "",
                            fontSize = 12.sp,
                            color = if (r.isPublished) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ScheduleTab() {
    var list by remember { mutableStateOf<List<AdminScheduleQuery.AdminAnimeSchedule>?>(null) }
    var releases by remember { mutableStateOf<List<AdminRelease>>(emptyList()) }
    var adding by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    suspend fun load() { list = apollo.query(AdminScheduleQuery(Optional.present(300))).execute().data?.adminAnimeSchedule.orEmpty() }
    LaunchedEffect(Unit) {
        load()
        releases = apollo.query(AdminReleasesQuery(Optional.Absent, Optional.present(500), Optional.present(0))).execute().data?.adminAnimeReleases?.map { it.adminRelease }.orEmpty()
    }
    if (adding) {
        var releaseId by remember { mutableStateOf<Int?>(null) }
        var number by remember { mutableStateOf("") }
        var at by remember { mutableStateOf(formatLocal(Clock.System.now().toEpochMilliseconds() + 7 * 86_400_000L)) }
        var filter by remember { mutableStateOf("") }
        var err by remember { mutableStateOf<String?>(null) }
        AlertDialog(
            onDismissRequest = { adding = false },
            title = { Text("Запланировать серию") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(filter, { filter = it }, placeholder = { Text("Найти релиз") }, singleLine = true)
                    LazyColumn(Modifier.heightIn(max = 180.dp)) {
                        items(releases.filter { filter.isBlank() || it.animeCard.title.contains(filter, true) }, key = { it.animeCard.id }) { r ->
                            Text(
                                (if (releaseId == r.animeCard.id) "✓ " else "") + r.animeCard.title,
                                fontWeight = if (releaseId == r.animeCard.id) FontWeight.Bold else FontWeight.Normal,
                                modifier = Modifier.fillMaxWidth().clickable {
                                    releaseId = r.animeCard.id
                                    if (number.isBlank()) number = ((r.animeCard.latestEpisode?.number ?: 0) + 1).toString()
                                }.padding(vertical = 6.dp),
                            )
                        }
                    }
                    OutlinedTextField(number, { number = it.filter(Char::isDigit) }, label = { Text("Номер серии") }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    OutlinedTextField(at, { at = it }, label = { Text("Выход: ДД.ММ.ГГГГ ЧЧ:ММ") }, singleLine = true)
                    err?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    val rid = releaseId ?: return@TextButton run { err = "Выберите релиз" }
                    val n = number.toIntOrNull() ?: return@TextButton run { err = "Укажите номер" }
                    val ms = parseLocal(at) ?: return@TextButton run { err = "Дата в формате 05.03.2026 18:30" }
                    scope.launch {
                        val r = apollo.mutation(SaveAnimeScheduleMutation(AnimeScheduleInput(rid, n, ms))).execute()
                        if (r.data != null) { adding = false; load() } else err = r.errorText() ?: "Не сохранилось"
                    }
                }) { Text("Сохранить") }
            },
            dismissButton = { TextButton(onClick = { adding = false }) { Text("Отмена") } },
        )
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp)) {
        item { Button(onClick = { adding = true }) { Text("Запланировать серию") } }
        val l = list
        when {
            l == null -> item { CircularProgressIndicator(Modifier.padding(24.dp)) }
            l.isEmpty() -> item { Text("Расписание пустое", modifier = Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant) }
            else -> items(l, key = { it.id }) { e ->
                val past = e.airAt < Clock.System.now().toEpochMilliseconds()
                Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(e.release.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text("Эпизод ${e.episodeNumber} • ${formatLocal(e.airAt)}" + if (past) " • прошла" else "", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    TextButton(onClick = {
                        scope.launch { if (apollo.mutation(DeleteAnimeScheduleMutation(e.id)).execute().data?.deleteAnimeSchedule == true) load() }
                    }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
                }
            }
        }
    }
}

@Composable
private fun GenresTab() {
    var list by remember { mutableStateOf<List<AdminGenresQuery.AdminAnimeGenre>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() { list = apollo.query(AdminGenresQuery()).execute().data?.adminAnimeGenres.orEmpty() }
    LaunchedEffect(Unit) { load() }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp)) {
        item { Text("Жанры создаются сами при сохранении релиза. Удалить можно только неиспользуемый.", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        error?.let { item { Text(it, color = MaterialTheme.colorScheme.error) } }
        items(list.orEmpty(), key = { it.id }) { g ->
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(g.name, modifier = Modifier.weight(1f))
                Text("${g.releasesCount}", color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (g.releasesCount == 0) TextButton(onClick = {
                    scope.launch {
                        val r = apollo.mutation(DeleteAnimeGenreMutation(g.id)).execute()
                        if (r.data?.deleteAnimeGenre == true) load() else error = r.errorText() ?: "Не удалилось"
                    }
                }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
            }
        }
    }
}

// ---------- Релиз: карточка, серии, «Где смотреть» ----------

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun AnimeAdminReleaseScreen(id: Int?, onBack: () -> Unit, onSaved: (Int) -> Unit) {
    var release by remember { mutableStateOf<AdminRelease?>(null) }
    var loaded by remember { mutableStateOf(id == null) }
    LaunchedEffect(id) {
        if (id != null) {
            release = apollo.query(AdminReleasesQuery(Optional.Absent, Optional.present(1000), Optional.present(0))).execute()
                .data?.adminAnimeReleases?.map { it.adminRelease }?.firstOrNull { it.animeCard.id == id }
            loaded = true
        }
    }
    if (!loaded) return Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
    val r = release
    val c = r?.animeCard
    var title by remember(r) { mutableStateOf(c?.title.orEmpty()) }
    var original by remember(r) { mutableStateOf(c?.originalTitle.orEmpty()) }
    var description by remember(r) { mutableStateOf(r?.description.orEmpty()) }
    var year by remember(r) { mutableStateOf((c?.year ?: Instant.fromEpochMilliseconds(Clock.System.now().toEpochMilliseconds()).toLocalDateTime(TimeZone.currentSystemDefault()).year).toString()) }
    var season by remember(r) { mutableStateOf(c?.season ?: Seasons[0]) }
    var type by remember(r) { mutableStateOf(c?.type ?: Types[0]) }
    var age by remember(r) { mutableStateOf(c?.ageRating ?: "16+") }
    var status by remember(r) { mutableStateOf(c?.status ?: "ongoing") }
    var franchise by remember(r) { mutableStateOf(r?.franchise.orEmpty()) }
    var genres by remember(r) { mutableStateOf(c?.genres?.joinToString(", ") { it.name }.orEmpty()) }
    var published by remember(r) { mutableStateOf(r?.isPublished ?: false) }
    var poster by remember { mutableStateOf<PickedMedia?>(null) }
    var preview by remember { mutableStateOf<PickedMedia?>(null) }
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<Pair<String, Boolean>?>(null) }
    var askDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val pickPoster = rememberMediaPicker { poster = it.firstOrNull { p -> !p.isVideo } }
    val pickPreview = rememberMediaPicker { preview = it.firstOrNull { p -> !p.isVideo } }

    fun save() {
        val y = year.toIntOrNull()
        if (title.isBlank() || y == null) {
            message = "Нужны название и год" to false
            return
        }
        busy = true
        scope.launch {
            val res = apollo.mutation(
                SaveAnimeReleaseMutation(
                    AnimeReleaseInput(
                        id = Optional.presentIfNotNull(c?.id),
                        title = title.trim(),
                        originalTitle = Optional.present(original.trim()),
                        description = Optional.present(description.trim()),
                        year = y,
                        season = season,
                        type = type,
                        ageRating = age,
                        status = status,
                        franchise = Optional.present(franchise.trim()),
                        isPublished = Optional.present(published),
                        poster = Optional.presentIfNotNull(poster?.upload),
                        preview = Optional.presentIfNotNull(preview?.upload),
                        genres = Optional.present(genres.split(',').map { it.trim() }.filter { it.isNotEmpty() }),
                    ),
                ),
            ).execute()
            busy = false
            val saved = res.data?.saveAnimeRelease?.adminRelease
            if (saved != null) {
                release = saved
                poster = null
                preview = null
                message = "Сохранено" to true
                if (c == null) onSaved(saved.animeCard.id)
            } else {
                message = (res.errorText() ?: "Не сохранилось") to false
            }
        }
    }

    if (askDelete && c != null) {
        AlertDialog(
            onDismissRequest = { askDelete = false },
            title = { Text("Удалить «${c.title}»?") },
            text = { Text("Удалятся все серии, расписание и комментарии к сериям.") },
            confirmButton = {
                TextButton(onClick = {
                    askDelete = false
                    scope.launch { if (apollo.mutation(DeleteAnimeReleaseMutation(c.id)).execute().data?.deleteAnimeRelease == true) onBack() }
                }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { askDelete = false }) { Text("Отмена") } },
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { Back(onBack) },
                title = { Text(c?.title ?: "Новый релиз", fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                actions = { TextButton(onClick = ::save, enabled = !busy) { Text(if (busy) "Сохраняю…" else "Сохранить") } },
            )
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            message?.let { (t, ok) -> Text(t, color = if (ok) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error) }
            OutlinedTextField(title, { title = it }, label = { Text("Название") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(original, { original = it }, label = { Text("Оригинальное название") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(description, { description = it }, label = { Text("Описание") }, minLines = 3, modifier = Modifier.fillMaxWidth())
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(year, { year = it.filter(Char::isDigit).take(4) }, label = { Text("Год") }, singleLine = true, modifier = Modifier.width(110.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                OutlinedTextField(franchise, { franchise = it }, label = { Text("Франшиза") }, singleLine = true, modifier = Modifier.weight(1f))
            }
            Choice("Сезон", season, Seasons.map { it to it }) { season = it }
            Choice("Тип", type, Types.map { it to it }) { type = it }
            Choice("Возраст", age, Ages.map { it to it }) { age = it }
            Choice("Статус", status, Statuses) { status = it }
            OutlinedTextField(genres, { genres = it }, label = { Text("Жанры через запятую") }, modifier = Modifier.fillMaxWidth())
            Row(Modifier.fillMaxWidth().clickable { published = !published }, verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Опубликован")
                    Text("Черновик видят только администраторы", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = published, onCheckedChange = { published = it })
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                ImageSlot("Постер", poster, c?.poster, 2f / 3f, pickPoster)
                ImageSlot("Кадр-превью", preview, c?.preview, 16f / 9f, pickPreview)
            }
            if (c != null) {
                HorizontalDivider(Modifier.padding(vertical = 8.dp))
                EpisodesSection(c.id, c.title)
                HorizontalDivider(Modifier.padding(vertical = 8.dp))
                OutlinedButton(onClick = { askDelete = true }) { Text("Удалить релиз", color = MaterialTheme.colorScheme.error) }
            }
            Spacer(Modifier.height(40.dp))
        }
    }
}

@Composable
private fun ImageSlot(label: String, picked: PickedMedia?, current: String?, ratio: Float, onPick: () -> Unit) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Box(
            Modifier.height(120.dp).aspectRatio(ratio).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant).clickable(onClick = onPick),
            contentAlignment = Alignment.Center,
        ) {
            val model: Any? = picked?.preview ?: animeImage(current)
            if (model != null) AsyncImage(model, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) else LineIcon(LineIcons.Plus)
        }
        Text(label + if (picked != null) " ✓" else "", fontSize = 12.sp)
    }
}

/** Серии релиза: список, добавление (с загрузкой видео), правка, отметки опенинга, ссылки «Где смотреть». */
@Composable
private fun EpisodesSection(releaseId: Int, releaseTitle: String) {
    var episodes by remember { mutableStateOf<List<AdminEpisode>?>(null) }
    var links by remember { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    var editing by remember { mutableStateOf<AdminEpisode?>(null) }
    var creating by remember { mutableStateOf(false) }
    var info by remember { mutableStateOf<String?>(null) }
    var detecting by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    suspend fun load() {
        val d = apollo.query(AdminEpisodesQuery(releaseId)).execute().data
        episodes = d?.adminAnimeEpisodes?.map { it.adminEpisode }?.sortedBy { it.number }.orEmpty()
        links = d?.adminAnimeWatchLinks?.map { it.title to it.url }.orEmpty()
    }
    LaunchedEffect(releaseId) { load() }
    val list = episodes
    if (creating || editing != null) {
        EpisodeDialog(
            releaseId,
            editing,
            nextNumber = (list?.maxOfOrNull { it.number } ?: 0) + 1,
            onClose = { creating = false; editing = null },
        ) {
            creating = false
            editing = null
            scope.launch { load() }
        }
    }
    Text("Серии · ${list?.size ?: 0}", fontWeight = FontWeight.Bold, fontSize = 17.sp)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = { creating = true }) { Text("Серия") }
        OutlinedButton(enabled = !detecting && !list.isNullOrEmpty(), onClick = {
            detecting = true
            scope.launch {
                val r = apollo.mutation(DetectAnimeMarksMutation(releaseId)).execute()
                detecting = false
                info = r.data?.detectAnimeMarks?.let { "Опенинги и эндинги найдены в сериях: $it" } ?: (r.errorText() ?: "Не получилось")
                load()
            }
        }) { Text(if (detecting) "Ищу…" else "Найти опенинги") }
    }
    info?.let { Text(it, fontSize = 13.sp) }
    list?.forEach { e ->
        Row(Modifier.fillMaxWidth().clickable { editing = e }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(e.number.toString(), fontWeight = FontWeight.Bold, modifier = Modifier.width(36.dp))
            Column(Modifier.weight(1f)) {
                Text(e.title.ifBlank { "Эпизод ${e.number}" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    formatLocal(e.publishedAt) + (if (e.duration.isNotBlank()) " • ${e.duration}" else "") +
                        (if (e.video.isBlank()) " • без видео" else if (e.hls.isBlank()) " • видео" else " • HLS") +
                        if (e.openingEnd > 0) " • опенинг ✓" else "",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            LineIcon(LineIcons.Edit, 18.dp)
        }
    }
    HorizontalDivider(Modifier.padding(vertical = 8.dp))
    WatchLinksEditor(releaseId, releaseTitle, links) { scope.launch { load() } }
}

@Composable
private fun EpisodeDialog(releaseId: Int, episode: AdminEpisode?, nextNumber: Int, onClose: () -> Unit, onSaved: () -> Unit) {
    var number by remember { mutableStateOf((episode?.number ?: nextNumber).toString()) }
    var title by remember { mutableStateOf(episode?.title.orEmpty()) }
    var description by remember { mutableStateOf(episode?.description.orEmpty()) }
    var duration by remember { mutableStateOf(episode?.duration.orEmpty()) }
    var at by remember { mutableStateOf(formatLocal(episode?.publishedAt ?: Clock.System.now().toEpochMilliseconds())) }
    fun secs(v: Double) = if (v <= 0) "" else mediaTime(v)
    var opStart by remember { mutableStateOf(secs(episode?.openingStart ?: 0.0)) }
    var opEnd by remember { mutableStateOf(secs(episode?.openingEnd ?: 0.0)) }
    var edStart by remember { mutableStateOf(secs(episode?.endingStart ?: 0.0)) }
    var edEnd by remember { mutableStateOf(secs(episode?.endingEnd ?: 0.0)) }
    var video by remember { mutableStateOf<PickedMedia?>(null) }
    var preview by remember { mutableStateOf<PickedMedia?>(null) }
    var progress by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var askDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val pickVideo = rememberFilePicker("video/*") { video = it.firstOrNull() }
    val pickPreview = rememberMediaPicker { preview = it.firstOrNull { p -> !p.isVideo } }

    fun save() {
        val n = number.toIntOrNull() ?: return run { error = "Укажите номер" }
        val ms = parseLocal(at) ?: return run { error = "Дата в формате 05.03.2026 18:30" }
        val marks = listOf(opStart, opEnd, edStart, edEnd).map { parseSeconds(it) }
        if (marks.any { it == null }) return run { error = "Отметки — в виде 1:30 или 90" }
        busy = true
        error = null
        scope.launch {
            // Сначала видео потоком (если выбрано), потом короткий запрос с путём
            var uploaded: String? = null
            video?.let { v ->
                progress = 0
                val res = uploadAnimeVideo(v) { progress = it }
                progress = null
                uploaded = res.getOrElse {
                    error = it.message ?: "Видео не загрузилось"
                    busy = false
                    return@launch
                }
            }
            val r = apollo.mutation(
                SaveAnimeEpisodeMutation(
                    AnimeEpisodeInput(
                        id = Optional.presentIfNotNull(episode?.id),
                        releaseId = releaseId,
                        number = n,
                        title = Optional.present(title.trim()),
                        description = Optional.present(description.trim()),
                        duration = Optional.present(duration.trim()),
                        publishedAt = Optional.present(ms),
                        videoFile = Optional.presentIfNotNull(uploaded),
                        preview = Optional.presentIfNotNull(preview?.upload),
                    ),
                ),
            ).execute()
            val saved = r.data?.saveAnimeEpisode?.adminEpisode
            if (saved == null) {
                uploaded?.let { deleteUploadedAnimeVideo(it) }
                error = r.errorText() ?: "Серия не сохранилась"
                busy = false
                return@launch
            }
            val (a, b, c2, d) = marks.map { it!! }
            if (a != saved.openingStart || b != saved.openingEnd || c2 != saved.endingStart || d != saved.endingEnd) {
                apollo.mutation(SaveEpisodeMarksMutation(AnimeEpisodeMarksInput(saved.id, a, b, c2, d))).execute()
            }
            busy = false
            onSaved()
        }
    }

    if (askDelete && episode != null) {
        AlertDialog(
            onDismissRequest = { askDelete = false },
            title = { Text("Удалить эпизод ${episode.number}?") },
            confirmButton = {
                TextButton(onClick = {
                    askDelete = false
                    scope.launch { if (apollo.mutation(DeleteAnimeEpisodeMutation(episode.id)).execute().data?.deleteAnimeEpisode == true) onSaved() }
                }) { Text("Удалить", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { askDelete = false }) { Text("Отмена") } },
        )
    }
    AlertDialog(
        onDismissRequest = { if (!busy) onClose() },
        title = { Text(if (episode == null) "Новая серия" else "Эпизод ${episode.number}") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(number, { number = it.filter(Char::isDigit) }, label = { Text("№") }, singleLine = true, modifier = Modifier.width(80.dp), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    OutlinedTextField(duration, { duration = it }, label = { Text("Длительность") }, placeholder = { Text("24:00") }, singleLine = true, modifier = Modifier.weight(1f))
                }
                OutlinedTextField(title, { title = it }, label = { Text("Название") }, singleLine = true)
                OutlinedTextField(description, { description = it }, label = { Text("Описание") }, maxLines = 4)
                OutlinedTextField(at, { at = it }, label = { Text("Выход: ДД.ММ.ГГГГ ЧЧ:ММ") }, singleLine = true)
                OutlinedButton(onClick = pickVideo, enabled = !busy) {
                    Text(video?.let { "Видео: ${it.name}" } ?: if (episode?.video?.isNotBlank() == true) "Заменить видео" else "Выбрать видео")
                }
                OutlinedButton(onClick = pickPreview, enabled = !busy) { Text(if (preview != null) "Кадр выбран ✓" else "Кадр-превью") }
                Text("Опенинг и эндинг (мин:сек)", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    OutlinedTextField(opStart, { opStart = it }, label = { Text("ОП от") }, singleLine = true, modifier = Modifier.weight(1f))
                    OutlinedTextField(opEnd, { opEnd = it }, label = { Text("до") }, singleLine = true, modifier = Modifier.weight(1f))
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    OutlinedTextField(edStart, { edStart = it }, label = { Text("ЭД от") }, singleLine = true, modifier = Modifier.weight(1f))
                    OutlinedTextField(edEnd, { edEnd = it }, label = { Text("до") }, singleLine = true, modifier = Modifier.weight(1f))
                }
                progress?.let {
                    Text("Загрузка видео: $it%", fontSize = 13.sp)
                    LinearProgressIndicator(progress = { it / 100f }, modifier = Modifier.fillMaxWidth())
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                if (episode != null) TextButton(onClick = { askDelete = true }, enabled = !busy) { Text("Удалить серию", color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = { TextButton(onClick = ::save, enabled = !busy) { Text(if (busy) "Сохраняю…" else "Сохранить") } },
        dismissButton = { TextButton(onClick = onClose, enabled = !busy) { Text("Отмена") } },
    )
}

@Composable
private fun WatchLinksEditor(releaseId: Int, releaseTitle: String, initial: List<Pair<String, String>>, onSaved: () -> Unit) {
    val links = remember(initial) { mutableStateListOf(*initial.toTypedArray()) }
    var msg by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Text("Где смотреть", fontWeight = FontWeight.Bold, fontSize = 17.sp)
    Text("Ссылки на легальные площадки для «$releaseTitle»", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
    links.forEachIndexed { i, (t, u) ->
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                OutlinedTextField(t, { links[i] = it to u }, label = { Text("Площадка") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                OutlinedTextField(u, { links[i] = t to it }, label = { Text("Ссылка") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
            IconButton(onClick = { links.removeAt(i) }) { LineIcon(LineIcons.Close, 20.dp) }
        }
    }
    Row {
        TextButton(onClick = { links.add("" to "") }) { Text("Ссылка") }
        TextButton(onClick = {
            scope.launch {
                val input = links.filter { it.first.isNotBlank() && it.second.isNotBlank() }.map { AnimeWatchLinkInput(it.first.trim(), it.second.trim()) }
                val r = apollo.mutation(SaveWatchLinksMutation(releaseId, input)).execute()
                msg = if (r.data != null) "Ссылки сохранены" else r.errorText() ?: "Не сохранилось"
                if (r.data != null) onSaved()
            }
        }) { Text("Сохранить ссылки") }
    }
    msg?.let { Text(it, fontSize = 13.sp, color = MaterialTheme.colorScheme.primary) }
}

// ---------- Расписание на неделю (для всех) ----------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnimeScheduleScreen(onBack: () -> Unit, onRelease: (Int) -> Unit) {
    var list by remember { mutableStateOf<List<ru.anidale.app.graphql.AnimeWeekScheduleQuery.AnimeSchedule>?>(null) }
    LaunchedEffect(Unit) {
        val now = Clock.System.now().toEpochMilliseconds()
        val dayStart = now - now % 86_400_000L - 86_400_000L
        list = apollo.query(ru.anidale.app.graphql.AnimeWeekScheduleQuery(dayStart, dayStart + 9 * 86_400_000L)).execute().data?.animeSchedule.orEmpty()
    }
    Scaffold(topBar = { TopAppBar(navigationIcon = { Back(onBack) }, title = { Text("Расписание", fontWeight = FontWeight.Bold) }) }) { padding ->
        val l = list
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(bottom = 24.dp)) {
            when {
                l == null -> item { Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
                l.isEmpty() -> item { Text("На ближайшую неделю ничего не запланировано", modifier = Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant) }
                else -> l.sortedBy { it.airAt }.groupBy { dayTime(it.airAt).substringBefore(',') }.forEach { (day, entries) ->
                    item(key = "d$day") { Text(day.replaceFirstChar { it.uppercase() }, fontWeight = FontWeight.Bold, fontSize = 17.sp, modifier = Modifier.padding(start = 16.dp, top = 16.dp, bottom = 4.dp)) }
                    items(entries, key = { it.id }) { e ->
                        Row(Modifier.fillMaxWidth().clickable { onRelease(e.release.id) }.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.width(44.dp).aspectRatio(2f / 3f).clip(RoundedCornerShape(6.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
                                animeImage(e.release.poster)?.let { AsyncImage(it, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
                            }
                            Column(Modifier.weight(1f).padding(start = 12.dp)) {
                                Text(e.release.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text("Эпизод ${e.episodeNumber}", fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Text(dayTime(e.airAt).substringAfter(", "), color = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
        }
    }
}
