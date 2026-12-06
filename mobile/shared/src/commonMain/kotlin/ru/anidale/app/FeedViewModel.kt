package ru.anidale.app

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.apollographql.apollo.api.Optional
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.anidale.app.graphql.ArchivePostMutation
import ru.anidale.app.graphql.BookmarkPostMutation
import ru.anidale.app.graphql.EditPostMutation
import ru.anidale.app.graphql.PinPostMutation
import ru.anidale.app.graphql.PostsByTagQuery
import ru.anidale.app.graphql.SinglePostQuery
import ru.anidale.app.graphql.ViewPostsMutation
import ru.anidale.app.graphql.FeedQuery
import ru.anidale.app.graphql.RemovePostMutation
import ru.anidale.app.graphql.ReportPostMutation
import ru.anidale.app.graphql.RepostPostMutation
import ru.anidale.app.graphql.RetractPollVoteMutation
import ru.anidale.app.graphql.SetLikeMutation
import ru.anidale.app.graphql.UserPostsQuery
import ru.anidale.app.graphql.VotePollMutation

internal const val FEED_PAGE = 15

data class FeedState(
    val posts: List<FeedPost> = emptyList(),
    val loading: Boolean = true,
    val loadingMore: Boolean = false,
    val refreshing: Boolean = false,
    /** Дошли до конца ленты. */
    val end: Boolean = false,
    val error: String? = null,
    /** Короткое сообщение внизу: «Добавлено в закладки», «Жалоба отправлена». */
    val notice: String? = null,
)

/**
 * Список записей со страницами и действиями над ними (лайк, закладка, опрос, репост, удаление, жалоба).
 * fetch отдаёт страницу записей или текст ошибки — так один код служит и ленте, и странице человека.
 */
open class PostListViewModel(private val fetch: suspend (page: Int) -> Pair<List<FeedPost>?, String?>) : ViewModel() {
    private val _state = MutableStateFlow(FeedState())
    val state: StateFlow<FeedState> = _state.asStateFlow()
    private var page = 1

    init {
        load(reset = true)
    }

    fun refresh() {
        _state.update { it.copy(refreshing = true) }
        load(reset = true)
    }

    fun loadMore() {
        val s = _state.value
        if (s.loading || s.loadingMore || s.end) return
        _state.update { it.copy(loadingMore = true) }
        load(reset = false)
    }

    private fun load(reset: Boolean) {
        val next = if (reset) 1 else page + 1
        viewModelScope.launch {
            val (list, error) = fetch(next)
            _state.update { s ->
                if (list == null) {
                    s.copy(loading = false, loadingMore = false, refreshing = false, error = error)
                } else {
                    page = next
                    val known = if (reset) emptySet() else s.posts.map { it.id }.toSet()
                    s.copy(
                        posts = (if (reset) emptyList() else s.posts) + list.filter { it.id !in known },
                        loading = false,
                        loadingMore = false,
                        refreshing = false,
                        end = list.size < FEED_PAGE,
                        error = null,
                    )
                }
            }
        }
    }

    private fun change(id: Int, f: (FeedPost) -> FeedPost) =
        _state.update { s -> s.copy(posts = s.posts.map { if (it.id == id) f(it) else it }) }

    /** Добавить свежий пост сверху (после публикации). */
    fun prepend(post: FeedPost) = _state.update { s -> s.copy(posts = listOf(post) + s.posts.filter { it.id != post.id }) }

    fun noticeShown() = _state.update { it.copy(notice = null) }

    /** Короткая подсказка внизу списка («Ссылка скопирована»). */
    fun showNotice(text: String) = _state.update { it.copy(notice = text) }

    /** Лайк сразу на экране; если сервер не принял — возвращаем как было. */
    fun like(post: FeedPost) {
        val want = !post.liked
        change(post.id) { it.copy(liked = want, likes = it.likes + if (want) 1 else -1) }
        viewModelScope.launch {
            val r = apollo.mutation(SetLikeMutation(post.id, want)).execute()
            val st = r.data?.setLike
            if (st != null) change(post.id) { it.copy(liked = st.liked, likes = st.likesCount) }
            else change(post.id) { it.copy(liked = post.liked, likes = post.likes) }
        }
    }

    fun bookmark(post: FeedPost) {
        val want = !post.bookmarked
        change(post.id) { it.copy(bookmarked = want) }
        viewModelScope.launch {
            val ok = apollo.mutation(BookmarkPostMutation(post.id, want)).execute().data?.bookmarkPost == true
            if (ok) _state.update { it.copy(notice = if (want) "Добавлено в закладки" else "Убрано из закладок") }
            else change(post.id) { it.copy(bookmarked = post.bookmarked) }
        }
    }

    fun vote(post: FeedPost, poll: PollModel, optionIds: List<Int>) {
        viewModelScope.launch {
            val r = apollo.mutation(VotePollMutation(poll.id, optionIds)).execute()
            val p = r.data?.votePoll?.pollFields?.toModel()
            if (p != null) updatePoll(post.id, p) else _state.update { it.copy(notice = r.errorText() ?: "Голос не принят") }
        }
    }

    fun retract(post: FeedPost, poll: PollModel) {
        viewModelScope.launch {
            val r = apollo.mutation(RetractPollVoteMutation(poll.id)).execute()
            val p = r.data?.retractPollVote?.pollFields?.toModel()
            if (p != null) updatePoll(post.id, p) else _state.update { it.copy(notice = r.errorText()) }
        }
    }

    /** Опрос может быть и в самом посте, и в репостнутом оригинале. */
    private fun updatePoll(postId: Int, p: PollModel) = change(postId) { post ->
        if (post.poll?.id == p.id) post.copy(poll = p)
        else post.copy(repostOf = post.repostOf?.let { r -> if (r.poll?.id == p.id) r.copy(poll = p) else r })
    }

    fun remove(post: FeedPost) {
        viewModelScope.launch {
            val r = apollo.mutation(RemovePostMutation(post.id)).execute()
            if (r.data?.removePost == true) _state.update { s -> s.copy(posts = s.posts.filter { it.id != post.id }, notice = "Запись удалена") }
            else _state.update { it.copy(notice = r.errorText() ?: "Не удалось удалить") }
        }
    }

    fun report(post: FeedPost, reason: String) {
        viewModelScope.launch {
            val r = apollo.mutation(ReportPostMutation(post.id, reason)).execute()
            _state.update { it.copy(notice = if (r.data?.reportPost == true) "Жалоба отправлена" else r.errorText() ?: "Не отправилось") }
        }
    }

    fun repost(post: FeedPost, comment: String) {
        viewModelScope.launch {
            val r = apollo.mutation(RepostPostMutation(post.id, Optional.presentIfNotNull(comment.trim().ifBlank { null }))).execute()
            if (r.data?.repostPost != null) {
                change(post.id) { it.copy(reposts = it.reposts + 1) }
                _state.update { it.copy(notice = "Репост на вашей странице") }
            } else {
                _state.update { it.copy(notice = r.errorText() ?: "Не получилось") }
            }
        }
    }

    /** Править текст своей записи. */
    fun edit(post: FeedPost, text: String) {
        viewModelScope.launch {
            val r = apollo.mutation(EditPostMutation(post.id, text.trim())).execute()
            val p = r.data?.editPost?.postFields?.toModel()
            if (p != null) change(post.id) { p } else _state.update { it.copy(notice = r.errorText() ?: "Не сохранилось") }
        }
    }

    /** Закрепить на своей странице (закреплённая может быть одна) или открепить. */
    fun pin(post: FeedPost) {
        val want = !post.pinned
        viewModelScope.launch {
            val r = apollo.mutation(PinPostMutation(post.id, want)).execute()
            if (r.data?.pinPost == true) {
                _state.update { s ->
                    s.copy(
                        posts = s.posts.map { if (it.id == post.id) it.copy(pinned = want) else if (want) it.copy(pinned = false) else it },
                        notice = if (want) "Запись закреплена" else "Запись откреплена",
                    )
                }
            } else {
                _state.update { it.copy(notice = r.errorText() ?: "Не получилось") }
            }
        }
    }

    /** В архив (видна только вам) или обратно: из текущего списка запись уходит. */
    fun archive(post: FeedPost) {
        val want = !post.archived
        viewModelScope.launch {
            val r = apollo.mutation(ArchivePostMutation(post.id, want)).execute()
            if (r.data?.archivePost == true) {
                _state.update { s -> s.copy(posts = s.posts.filter { it.id != post.id }, notice = if (want) "Запись в архиве" else "Запись вернулась на страницу") }
            } else {
                _state.update { it.copy(notice = r.errorText() ?: "Не получилось") }
            }
        }
    }

    private val viewed = mutableSetOf<Int>()

    /** Засчитать просмотры показанных записей (каждую — один раз за экран) и обновить счётчики. */
    fun markViewed(ids: List<Int>) {
        val fresh = ids.filter { viewed.add(it) }.take(50)
        if (fresh.isEmpty()) return
        viewModelScope.launch {
            val r = apollo.mutation(ViewPostsMutation(fresh)).execute().data?.viewPosts ?: return@launch
            val map = r.associate { it.id to it.views }
            _state.update { s -> s.copy(posts = s.posts.map { p -> map[p.id]?.let { v -> p.copy(views = v) } ?: p }) }
        }
    }

    /** После комментариев: обновить счётчик у поста. */
    fun setCommentsCount(postId: Int, count: Int) = change(postId) { it.copy(comments = count) }
}

/** Общая лента. */
class FeedViewModel : PostListViewModel({ page ->
    val r = apollo.query(FeedQuery(FEED_PAGE, page)).execute()
    r.data?.getPosts?.map { it.postFields.toModel() } to r.errorText()
})

/** Записи на странице человека (с репостами), закреплённая — первой. */
class UserPostsViewModel(userId: Int, kind: String? = null) : PostListViewModel({ page ->
    val r = apollo.query(UserPostsQuery(userId, FEED_PAGE, page, Optional.presentIfNotNull(kind))).execute()
    r.data?.getPostsByUser?.map { it.postFields.toModel() } to r.errorText()
}) {
    init {
        // Новая запись с экрана «Новая запись» — сразу на стене профиля, не только в ленте
        if (kind == null) viewModelScope.launch { PostEvents.published.collect { if (it == userId) refresh() } }
    }
}

/** Опубликована своя запись: id владельца стены — страницы профиля обновляют записи. */
object PostEvents {
    val published = kotlinx.coroutines.flow.MutableSharedFlow<Int>(extraBufferCapacity = 4)
}

/** Записи с хэштегом. */
class TagPostsViewModel(tag: String) : PostListViewModel({ page ->
    val r = apollo.query(PostsByTagQuery(tag, FEED_PAGE, page)).execute()
    r.data?.getPostsByTag?.map { it.postFields.toModel() } to r.errorText()
})

/** Одна запись (по ссылке или из уведомления). */
class SinglePostViewModel(id: Int) : PostListViewModel({ page ->
    if (page > 1) {
        emptyList<FeedPost>() to null
    } else {
        val r = apollo.query(SinglePostQuery(id)).execute()
        val p = r.data?.getPost?.postFields?.toModel()
        (if (p != null) listOf(p) else if (r.exception == null && r.errors.isNullOrEmpty()) emptyList() else null) to (r.errorText() ?: "Запись удалена или недоступна")
    }
})
