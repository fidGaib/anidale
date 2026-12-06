package ru.anidale.app

import ru.anidale.app.graphql.fragment.CommentFields
import ru.anidale.app.graphql.fragment.ImageFields
import ru.anidale.app.graphql.fragment.OwnerFields
import ru.anidale.app.graphql.fragment.PollFields
import ru.anidale.app.graphql.fragment.PostFields
import ru.anidale.app.graphql.fragment.VideoFields

data class PostImage(val medium: String, val small: String, val width: Int, val height: Int)

data class PostVideo(val id: Int, val title: String, val file: String, val size: Int)

data class PostTrack(val id: Int, val title: String, val artist: String, val file: String)

data class PollOptionModel(val id: Int, val text: String, val votes: Int)

data class PollModel(
    val id: Int,
    val question: String,
    val anonymous: Boolean,
    val multiple: Boolean,
    val closed: Boolean,
    val endsAt: Long?,
    val votersCount: Int,
    val myVotes: List<Int>,
    val options: List<PollOptionModel>,
) {
    /** Итоги видны, если уже голосовал или опрос закрыт. */
    val showResults: Boolean get() = myVotes.isNotEmpty() || closed
}

/** Исходный пост репоста (краткая карточка внутри). */
data class RepostModel(
    val id: Int,
    val text: String,
    val date: Long,
    val author: Peer?,
    val images: List<PostImage>,
    val videos: List<PostVideo>,
    val poll: PollModel?,
)

data class FeedPost(
    val id: Int,
    val text: String,
    val date: Long,
    val edited: Boolean,
    val pinned: Boolean,
    val author: Peer?,
    /** Запись на стене сообщества: показывается его имя и аватар. */
    val community: Peer?,
    val likes: Int,
    val liked: Boolean,
    val comments: Int,
    val views: Int,
    val reposts: Int,
    val bookmarked: Boolean,
    val images: List<PostImage>,
    val videos: List<PostVideo>,
    val tracks: List<PostTrack>,
    val articleId: Int?,
    val articleTitle: String?,
    val articleExcerpt: String?,
    val poll: PollModel?,
    val repostOf: RepostModel?,
    /** Репост, у которого оригинал удалён. */
    val repostDeleted: Boolean,
    /** В архиве: видна только автору. */
    val archived: Boolean = false,
    /** Упоминания в тексте: логин в нижнем регистре → id человека (ссылкой становятся только они). */
    val mentions: Map<String, Int> = emptyMap(),
    /** Вид картинок, как выбрал автор: slider — по одной со свайпом, grid — сеткой. */
    val imageLayout: String = "slider",
)

fun OwnerFields.toPeer() = Peer(id ?: 0, login ?: "", avatar ?: "")

private fun ImageFields.toModel() = PostImage(medium ?: "", small ?: "", width, height)

private fun VideoFields.toModel() = PostVideo(id, title, file, size)

fun PollFields.toModel() = PollModel(
    id = id,
    question = question,
    anonymous = anonymous,
    multiple = multiple,
    closed = closed,
    endsAt = endsAt,
    votersCount = votersCount,
    myVotes = myVotes,
    options = options.map { PollOptionModel(it.id, it.text, it.votes) },
)

fun PostFields.toModel() = FeedPost(
    id = id ?: 0,
    text = description.orEmpty(),
    date = date ?: 0,
    edited = editedAt != null,
    pinned = pinned == true,
    author = user?.ownerFields?.toPeer(),
    community = community?.let { Peer(it.id, it.name, it.avatar) },
    likes = likesCount ?: 0,
    liked = liked == true,
    comments = commentsCount ?: 0,
    views = views ?: 0,
    reposts = repostsCount ?: 0,
    bookmarked = bookmarked == true,
    images = images.orEmpty().mapNotNull { it?.imageFields?.toModel() }.filter { it.medium.isNotBlank() },
    videos = videos.orEmpty().map { it.videoFields.toModel() },
    tracks = music.orEmpty().map { PostTrack(it.id ?: 0, it.title.orEmpty(), it.artist.orEmpty(), it.file.orEmpty()) },
    articleId = article?.id,
    articleTitle = article?.title,
    articleExcerpt = article?.excerpt,
    poll = poll?.pollFields?.toModel(),
    repostOf = repostOf?.let { r ->
        RepostModel(
            id = r.id ?: 0,
            text = r.description.orEmpty(),
            date = r.date ?: 0,
            author = r.user?.ownerFields?.toPeer(),
            images = r.images.orEmpty().mapNotNull { it?.imageFields?.toModel() }.filter { it.medium.isNotBlank() },
            videos = r.videos.orEmpty().map { it.videoFields.toModel() },
            poll = r.poll?.pollFields?.toModel(),
        )
    },
    repostDeleted = repostDeleted == true,
    archived = archived == true,
    mentions = mentions.associate { it.login.lowercase() to (it.user.id ?: 0) },
    imageLayout = if (imageLayout == "grid") "grid" else "slider",
)

data class CommentModel(
    val id: Int,
    val text: String,
    val date: Long,
    val edited: Boolean,
    val deleted: Boolean,
    val author: Peer?,
    /** Кому ответили («имя → имя»). */
    val replyTo: Peer?,
    val rootId: Int?,
    val repliesCount: Int,
)

fun CommentFields.toModel() = CommentModel(
    id = id ?: 0,
    text = text.orEmpty(),
    date = date ?: 0,
    edited = editedAt != null,
    deleted = deleted,
    author = user?.ownerFields?.toPeer(),
    replyTo = replyTo?.ownerFields?.toPeer(),
    rootId = rootId,
    repliesCount = repliesCount,
)

/** Число для счётчиков: 999, 1,2 тыс., 15 тыс., 1,3 млн. */
fun compactCount(n: Int): String = when {
    n < 1000 -> n.toString()
    n < 10_000 -> "${n / 1000},${(n % 1000) / 100} тыс.".replace(",0 ", " ")
    n < 1_000_000 -> "${n / 1000} тыс."
    else -> "${n / 1_000_000},${(n % 1_000_000) / 100_000} млн".replace(",0 ", " ")
}
