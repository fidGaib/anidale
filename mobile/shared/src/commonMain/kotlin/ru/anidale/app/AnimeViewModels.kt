package ru.anidale.app

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.datetime.DateTimeUnit
import kotlinx.datetime.LocalTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.atStartOfDayIn
import kotlinx.datetime.atTime
import kotlinx.datetime.minus
import kotlinx.datetime.plus
import kotlinx.datetime.toInstant
import kotlinx.datetime.toLocalDateTime
import ru.anidale.app.graphql.AddEpisodeCommentMutation
import ru.anidale.app.graphql.AnimeCatalogQuery
import ru.anidale.app.graphql.AnimeContinueQuery
import ru.anidale.app.graphql.AnimeFiltersQuery
import ru.anidale.app.graphql.AnimeHomeQuery
import ru.anidale.app.graphql.AnimeListCountsQuery
import ru.anidale.app.graphql.AnimeListQuery
import ru.anidale.app.graphql.AnimePlaybackQuery
import ru.anidale.app.graphql.AnimeProgressQuery
import ru.anidale.app.graphql.AnimeReleaseQuery
import ru.anidale.app.graphql.DeleteEpisodeCommentMutation
import ru.anidale.app.graphql.EpisodeCommentsQuery
import ru.anidale.app.graphql.SaveAnimeListEntryMutation
import ru.anidale.app.graphql.SaveAnimeProgressMutation
import ru.anidale.app.graphql.fragment.AnimeCard
import ru.anidale.app.graphql.fragment.AnimeEpisodeFields
import ru.anidale.app.graphql.fragment.AnimeProgressFields
import ru.anidale.app.graphql.type.AnimeReleaseFilter
import ru.anidale.app.graphql.type.AnimeWatchProgressInput
import kotlin.time.Clock

/** Статусы списков — как на сайте. */
val AnimeListStatuses = listOf(
    "watching" to "Смотрю",
    "planned" to "Запланировано",
    "completed" to "Просмотрено",
    "dropped" to "Брошено",
)

val AnimeStatusLabel = mapOf("ongoing" to "Онгоинг", "completed" to "Завершён", "announced" to "Анонс")

/** Постер, кадр, жанр: в хранилище варианты -480 и -960 в webp, путь без расширения. */
fun animeImage(path: String?, width: Int = 480): String? = when {
    path.isNullOrBlank() -> null
    // Импорт из Shikimori/AniList: постер — внешняя ссылка источника, отдаём как есть
    path.startsWith("http://") || path.startsWith("https://") -> path
    else -> storageUrl("$path-$width.webp")
}

/** Можно ли смотреть серии в приложении — решает сервер, как и на сайте. Ответ запоминаем. */
object AnimePlayback {
    private var cached: Boolean? = null
    suspend fun get(): Boolean {
        cached?.let { return it }
        val v = apollo.query(AnimePlaybackQuery()).execute().data?.animePlayback
        if (v != null) cached = v
        return v == true
    }
}

// ---------- Главная каталога ----------

data class AnimeHomeState(
    val loading: Boolean = true,
    val error: String? = null,
    val playback: Boolean = false,
    val home: AnimeHomeQuery.AnimeHome? = null,
    val continueWatching: List<AnimeProgressFields> = emptyList(),
)

class AnimeHomeViewModel : ViewModel() {
    private val _state = MutableStateFlow(AnimeHomeState())
    val state: StateFlow<AnimeHomeState> = _state.asStateFlow()

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            // Расписание: вчера, сегодня и завтра целиком — как на сайте
            val zone = TimeZone.currentSystemDefault()
            val today = Clock.System.now().toLocalDateTime(zone).date
            val from = today.minus(1, DateTimeUnit.DAY).atStartOfDayIn(zone).toEpochMilliseconds()
            val to = today.plus(1, DateTimeUnit.DAY).atTime(LocalTime(23, 59, 59)).toInstant(zone).toEpochMilliseconds()
            val playback = AnimePlayback.get()
            val r = apollo.query(AnimeHomeQuery(from, to)).execute()
            val cont = if (playback) {
                apollo.query(AnimeContinueQuery(Optional.present(10))).execute().data?.animeContinueWatching
                    ?.map { it.animeProgressFields }.orEmpty()
            } else {
                emptyList()
            }
            _state.update {
                it.copy(loading = false, error = if (r.data == null) r.errorText() else null, playback = playback, home = r.data?.animeHome, continueWatching = cont)
            }
        }
    }
}

// ---------- Каталог ----------

data class CatalogFilter(
    val search: String = "",
    val genreId: Int? = null,
    val genreName: String? = null,
    val year: Int? = null,
    val type: String? = null,
    val status: String? = null,
    val franchise: String? = null,
    /** new — сначала новые, title — по названию */
    val sort: String = "new",
)

data class CatalogState(
    val filter: CatalogFilter = CatalogFilter(),
    val items: List<AnimeCard> = emptyList(),
    val total: Int = 0,
    val loading: Boolean = true,
    val loadingMore: Boolean = false,
    val error: String? = null,
    val years: List<Int> = emptyList(),
    val types: List<String> = emptyList(),
    val genres: List<Pair<Int, String>> = emptyList(),
)

private const val CATALOG_PAGE = 24

class AnimeCatalogViewModel(start: CatalogFilter) : ViewModel() {
    private val _state = MutableStateFlow(CatalogState(filter = start))
    val state: StateFlow<CatalogState> = _state.asStateFlow()
    private var job: Job? = null

    init {
        load(reset = true, debounce = false)
        viewModelScope.launch {
            val f = apollo.query(AnimeFiltersQuery()).execute().data?.animeFilters ?: return@launch
            _state.update { s -> s.copy(years = f.years, types = f.types, genres = f.genres.map { it.id to it.name }) }
        }
    }

    fun setFilter(f: CatalogFilter) {
        val searchOnly = f.copy(search = "") == _state.value.filter.copy(search = "")
        _state.update { it.copy(filter = f) }
        load(reset = true, debounce = searchOnly)
    }

    fun loadMore() {
        val s = _state.value
        if (s.loading || s.loadingMore || s.items.size >= s.total) return
        _state.update { it.copy(loadingMore = true) }
        load(reset = false, debounce = false)
    }

    private fun load(reset: Boolean, debounce: Boolean) {
        if (reset) job?.cancel()
        job = viewModelScope.launch {
            if (reset) _state.update { it.copy(loading = true) }
            // Поиск — по мере набора, но не на каждую букву
            if (debounce) delay(350)
            val f = _state.value.filter
            val offset = if (reset) 0 else _state.value.items.size
            val input = AnimeReleaseFilter(
                search = Optional.presentIfNotNull(f.search.trim().ifBlank { null }),
                genreId = Optional.presentIfNotNull(f.genreId),
                year = Optional.presentIfNotNull(f.year),
                type = Optional.presentIfNotNull(f.type),
                status = Optional.presentIfNotNull(f.status),
                franchise = Optional.presentIfNotNull(f.franchise),
            )
            val r = apollo.query(
                AnimeCatalogQuery(Optional.present(input), Optional.present(f.sort), Optional.present(CATALOG_PAGE), Optional.present(offset)),
            ).execute()
            val page = r.data?.animeCatalog
            _state.update { s ->
                if (page == null) {
                    s.copy(loading = false, loadingMore = false, error = r.errorText())
                } else {
                    val list = page.items.map { it.animeCard }
                    val known = if (reset) emptySet() else s.items.map { it.id }.toSet()
                    s.copy(
                        items = (if (reset) emptyList() else s.items) + list.filter { it.id !in known },
                        total = page.total,
                        loading = false,
                        loadingMore = false,
                        error = null,
                    )
                }
            }
        }
    }
}

// ---------- Релиз ----------

data class ReleaseState(
    val loading: Boolean = true,
    val error: String? = null,
    val release: AnimeReleaseQuery.AnimeRelease? = null,
    val playback: Boolean = false,
    val progress: AnimeProgressFields? = null,
    val listStatus: String = "",
    val score: Int? = null,
    val notice: String? = null,
)

class ReleaseViewModel(private val id: Int) : ViewModel() {
    private val _state = MutableStateFlow(ReleaseState())
    val state: StateFlow<ReleaseState> = _state.asStateFlow()

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            val playback = AnimePlayback.get()
            val r = apollo.query(AnimeReleaseQuery(id)).execute()
            val rel = r.data?.animeRelease
            val progress = if (playback && rel != null) apollo.query(AnimeProgressQuery(id)).execute().data?.animeWatchProgress?.animeProgressFields else null
            _state.update {
                it.copy(
                    loading = false,
                    error = if (rel == null) r.errorText() ?: "Релиз не найден" else null,
                    release = rel,
                    playback = playback,
                    progress = progress,
                    listStatus = rel?.myList?.status.orEmpty(),
                    score = rel?.myList?.score,
                )
            }
        }
    }

    /** Статус в списке и оценка; повторное нажатие на тот же статус убирает его. */
    fun setList(status: String, score: Int?) {
        val before = _state.value
        _state.update { it.copy(listStatus = status, score = score) }
        viewModelScope.launch {
            val r = apollo.mutation(SaveAnimeListEntryMutation(id, status, Optional.presentIfNotNull(score))).execute()
            if (r.exception != null || !r.errors.isNullOrEmpty()) {
                _state.update { it.copy(listStatus = before.listStatus, score = before.score, notice = r.errorText() ?: "Не сохранилось") }
            } else {
                val e = r.data?.saveAnimeListEntry
                _state.update { it.copy(listStatus = e?.status.orEmpty(), score = e?.score) }
            }
        }
    }

    fun noticeShown() = _state.update { it.copy(notice = null) }
}

// ---------- Просмотр серии ----------

data class EpisodeComment(val id: Int, val text: String, val date: Long, val authorId: Int, val login: String, val avatar: String)

data class WatchState(
    val loading: Boolean = true,
    val error: String? = null,
    val release: AnimeReleaseQuery.AnimeRelease? = null,
    /** Серии по порядку номеров */
    val episodes: List<AnimeEpisodeFields> = emptyList(),
    val episodeId: Int? = null,
    /** С какой секунды начать текущую серию */
    val startAt: Double = 0.0,
    val comments: List<EpisodeComment> = emptyList(),
    val commentsLoading: Boolean = false,
    val commentsEnd: Boolean = false,
    val sending: Boolean = false,
    val notice: String? = null,
    /** Комната совместного просмотра; null — смотрим одни. */
    val party: Party? = null,
    val partyBusy: Boolean = false,
) {
    val episode get() = episodes.firstOrNull { it.id == episodeId }
    val index get() = episodes.indexOfFirst { it.id == episodeId }
}

private const val COMMENTS_PAGE = 30

/** Выход из комнаты, когда экран уже закрыт. */
private val partyScope = kotlinx.coroutines.CoroutineScope(kotlinx.coroutines.SupervisorJob())

class WatchViewModel(private val releaseId: Int, requested: Int?, private val partyCode: String? = null) : ViewModel() {
    private val _state = MutableStateFlow(WatchState())
    val state: StateFlow<WatchState> = _state.asStateFlow()
    private var lastSaved = 0L

    /** Управление плеером для совместного просмотра. */
    val control = PlayerControl()
    private var syncJob: Job? = null

    init {
        viewModelScope.launch {
            val r = apollo.query(AnimeReleaseQuery(releaseId)).execute()
            val rel = r.data?.animeRelease
            if (rel == null) {
                _state.update { it.copy(loading = false, error = r.errorText() ?: "Релиз не найден") }
                return@launch
            }
            val eps = rel.episodes.map { it.animeEpisodeFields }.sortedBy { it.number }
            val progress = apollo.query(AnimeProgressQuery(releaseId)).execute().data?.animeWatchProgress?.animeProgressFields
            // Серия из ссылки; иначе продолжаем сохранённую (досмотренную — следующей), иначе последняя вышедшая
            val savedIndex = eps.indexOfFirst { it.id == progress?.episode?.id }
            val resume = if (savedIndex >= 0) {
                if (progress!!.completed) eps.getOrNull(savedIndex + 1) ?: eps[savedIndex] else eps[savedIndex]
            } else {
                null
            }
            val ep = eps.firstOrNull { it.id == requested } ?: resume ?: eps.lastOrNull()
            val startAt = if (ep != null && ep.id == progress?.episode?.id && !progress.completed) progress.position else 0.0
            _state.update { it.copy(loading = false, release = rel, episodes = eps, episodeId = ep?.id, startAt = startAt) }
            ep?.let { loadComments(it.id, reset = true) }
            partyCode?.takeIf { it.isNotBlank() }?.let { join(it) }
        }
        // События комнаты от других участников
        viewModelScope.launch {
            Realtime.events.collect { e ->
                if (e.type != "watchParty") return@collect
                val (p, action) = parseWsParty(e.data) ?: return@collect
                val mine = _state.value.party ?: return@collect
                if (p.code != mine.code) return@collect
                when (action) {
                    "close" -> _state.update { it.copy(party = null, notice = "${p.hostLogin} закрыл(а) комнату") }
                    "sync" -> { _state.update { it.copy(party = p) }; apply(p) }
                    else -> _state.update { it.copy(party = p) }
                }
            }
        }
        // Свои пауза и перемотка — в комнату (с небольшой задержкой, чтобы не слать каждую мелочь)
        viewModelScope.launch {
            control.userActions.collect {
                syncJob?.cancel()
                syncJob = launch {
                    delay(150)
                    sendSync(control.position, !control.playing)
                }
            }
        }
    }

    private suspend fun sendSync(position: Double, paused: Boolean) {
        val p = _state.value.party ?: return
        val ep = _state.value.episodeId ?: return
        apollo.mutation(ru.anidale.app.graphql.SyncWatchPartyMutation(p.code, ep, position, paused)).execute()
    }

    /** Подогнать плеер под комнату: серия, позиция (с поправкой на прошедшее время), пауза. */
    private fun apply(p: Party) {
        val elapsed = if (p.paused) 0.0 else ((Clock.System.now().toEpochMilliseconds() - p.updatedAt) / 1000.0).coerceAtLeast(0.0)
        val target = p.position + elapsed
        if (p.episodeId != _state.value.episodeId) {
            val ep = _state.value.episodes.firstOrNull { it.id == p.episodeId } ?: return
            switchTo(ep, target)
            viewModelScope.launch {
                delay(1500)
                control.play(!p.paused)
            }
            return
        }
        if (kotlin.math.abs(control.position - target) > 1.5) control.seek(target)
        control.play(!p.paused)
    }

    fun createParty() {
        val ep = _state.value.episodeId ?: return
        _state.update { it.copy(partyBusy = true) }
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.CreateWatchPartyMutation(releaseId, ep)).execute()
            val p = r.data?.createWatchParty?.watchPartyFields?.toParty()
            _state.update { it.copy(partyBusy = false, party = p, notice = if (p == null) r.errorText() ?: "Не получилось" else null) }
            if (p != null) sendSync(control.position, !control.playing)
        }
    }

    fun join(code: String) {
        _state.update { it.copy(partyBusy = true) }
        viewModelScope.launch {
            val r = apollo.mutation(ru.anidale.app.graphql.JoinWatchPartyMutation(code.trim())).execute()
            val p = r.data?.joinWatchParty?.watchPartyFields?.toParty()
            _state.update { it.copy(partyBusy = false, party = p, notice = if (p == null) r.errorText() ?: "Комната не найдена" else "Вы в комнате ${p.code}") }
            if (p != null) apply(p)
        }
    }

    fun leaveParty() {
        val p = _state.value.party ?: return
        _state.update { it.copy(party = null) }
        viewModelScope.launch { apollo.mutation(ru.anidale.app.graphql.LeaveWatchPartyMutation(p.code)).execute() }
    }

    override fun onCleared() {
        _state.value.party?.let { p ->
            // Ушли со страницы — выходим из комнаты (в фоне, экран уже закрыт)
            partyScope.launch { runCatching { apollo.mutation(ru.anidale.app.graphql.LeaveWatchPartyMutation(p.code)).execute() } }
        }
        super.onCleared()
    }

    private fun switchTo(ep: AnimeEpisodeFields, startAt: Double) {
        _state.update { it.copy(episodeId = ep.id, startAt = startAt, comments = emptyList(), commentsEnd = false) }
        lastSaved = 0
        loadComments(ep.id, reset = true)
    }

    fun select(ep: AnimeEpisodeFields) {
        if (ep.id == _state.value.episodeId) return
        switchTo(ep, 0.0)
        // В комнате смена серии — для всех
        if (_state.value.party != null) viewModelScope.launch { sendSync(0.0, false) }
    }

    fun next() = _state.value.let { s -> s.episodes.getOrNull(s.index + 1)?.let(::select) }
    fun previous() = _state.value.let { s -> s.episodes.getOrNull(s.index - 1)?.let(::select) }

    /** Позиция просмотра: не чаще раза в 10 секунд, в конце — сразу. */
    fun progress(position: Double, duration: Double, force: Boolean = false) {
        val ep = _state.value.episodeId ?: return
        val now = Clock.System.now().toEpochMilliseconds()
        if (!force && now - lastSaved < 10_000) return
        if (position < 1) return
        lastSaved = now
        viewModelScope.launch {
            apollo.mutation(SaveAnimeProgressMutation(AnimeWatchProgressInput(releaseId, ep, position, duration))).execute()
        }
    }

    fun loadMoreComments() {
        val s = _state.value
        val ep = s.episodeId ?: return
        if (s.commentsLoading || s.commentsEnd) return
        loadComments(ep, reset = false)
    }

    private fun loadComments(episodeId: Int, reset: Boolean) {
        _state.update { it.copy(commentsLoading = true) }
        viewModelScope.launch {
            val before = if (reset) null else _state.value.comments.lastOrNull()?.id
            val r = apollo.query(EpisodeCommentsQuery(episodeId, Optional.present(COMMENTS_PAGE), Optional.presentIfNotNull(before))).execute()
            val list = r.data?.animeEpisodeComments?.map {
                val a = it.author.ownerFields
                EpisodeComment(it.id, it.text, it.createdAt, a.id ?: 0, a.login.orEmpty(), a.avatar.orEmpty())
            }
            _state.update { s ->
                if (s.episodeId != episodeId) return@update s
                if (list == null) s.copy(commentsLoading = false, commentsEnd = true)
                else s.copy(
                    comments = (if (reset) emptyList() else s.comments) + list,
                    commentsLoading = false,
                    commentsEnd = list.size < COMMENTS_PAGE,
                )
            }
        }
    }

    fun send(text: String, done: () -> Unit) {
        val ep = _state.value.episodeId ?: return
        if (text.isBlank()) return
        _state.update { it.copy(sending = true) }
        viewModelScope.launch {
            val r = apollo.mutation(AddEpisodeCommentMutation(ep, text.trim())).execute()
            val c = r.data?.addAnimeEpisodeComment
            if (c != null) {
                val a = c.author.ownerFields
                _state.update { s ->
                    s.copy(
                        sending = false,
                        comments = listOf(EpisodeComment(c.id, c.text, c.createdAt, a.id ?: 0, a.login.orEmpty(), a.avatar.orEmpty())) + s.comments,
                        episodes = s.episodes.map { if (it.id == ep) it.copy(commentsCount = it.commentsCount + 1) else it },
                    )
                }
                done()
            } else {
                _state.update { it.copy(sending = false, notice = r.errorText() ?: "Не отправилось") }
            }
        }
    }

    fun remove(c: EpisodeComment) {
        viewModelScope.launch {
            val r = apollo.mutation(DeleteEpisodeCommentMutation(c.id)).execute()
            if (r.data?.deleteAnimeEpisodeComment == true) _state.update { s -> s.copy(comments = s.comments.filter { it.id != c.id }) }
            else _state.update { it.copy(notice = r.errorText() ?: "Не удалось удалить") }
        }
    }

    fun noticeShown() = _state.update { it.copy(notice = null) }
}

// ---------- Списки человека ----------

data class AnimeListsState(
    val status: String = "watching",
    val counts: Map<String, Int> = emptyMap(),
    val items: List<Pair<AnimeCard, Int?>> = emptyList(),
    val loading: Boolean = true,
)

class AnimeListsViewModel(private val userId: Int) : ViewModel() {
    private val _state = MutableStateFlow(AnimeListsState())
    val state: StateFlow<AnimeListsState> = _state.asStateFlow()

    init {
        viewModelScope.launch {
            val c = apollo.query(AnimeListCountsQuery(userId)).execute().data?.animeListCounts ?: return@launch
            _state.update {
                it.copy(counts = mapOf("watching" to c.watching, "planned" to c.planned, "completed" to c.completed, "dropped" to c.dropped))
            }
        }
        open("watching")
    }

    fun open(status: String) {
        _state.update { it.copy(status = status, loading = true, items = emptyList()) }
        viewModelScope.launch {
            val r = apollo.query(AnimeListQuery(userId, Optional.present(status), Optional.present(100), Optional.present(0))).execute()
            _state.update { s ->
                if (s.status != status) s
                else s.copy(loading = false, items = r.data?.animeList?.map { it.release.animeCard to it.score }.orEmpty())
            }
        }
    }
}
