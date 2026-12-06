import { graphql } from '../gql/gql'

export const POST_BY_USER = graphql(`
  query POST_BY_USER($id: Int!, $limit: Int!, $page: Int!, $search: String, $kind: String) {
    getPostsByUser(id: $id, limit: $limit, page: $page, search: $search, kind: $kind) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const POSTS = graphql(`
  query POSTS($limit: Int!, $page: Int!) {
    getPosts(limit: $limit, page: $page) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const GET_POST = graphql(`
  query GET_POST($id: Int!) {
    getPost(id: $id) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const CREATE_POST = graphql(`
  mutation CREATE_POST(
    $owner: Int!
    $description: String
    $images: [File!]
    $uncompressed: Boolean
    $videos: [File!]
    $communityId: Int
    $music: [File]
    $musicIds: [Int!]
    $videoIds: [Int!]
    $poll: PollInput
    $imageLayout: String
  ) {
    createPost(
      post: {
        owner: $owner
        description: $description
        images: $images
        uncompressed: $uncompressed
        videos: $videos
        communityId: $communityId
        music: $music
        musicIds: $musicIds
        videoIds: $videoIds
        poll: $poll
        imageLayout: $imageLayout
      }
    ) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const REMOVE_POST = graphql(`
  mutation REMOVE_POST($id: Int!) {
    removePost(id: $id)
  }
`)

export const EDIT_POST = graphql(`
  mutation EDIT_POST($id: Int!, $description: String!) {
    editPost(id: $id, description: $description) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      editedAt
    }
  }
`)

export const PIN_POST = graphql(`
  mutation PIN_POST($id: Int!, $pinned: Boolean!) {
    pinPost(id: $id, pinned: $pinned)
  }
`)

export const ARCHIVE_POST = graphql(`
  mutation ARCHIVE_POST($id: Int!, $archived: Boolean!) {
    archivePost(id: $id, archived: $archived)
  }
`)

export const BOOKMARK_POST = graphql(`
  mutation BOOKMARK_POST($id: Int!, $bookmarked: Boolean!) {
    bookmarkPost(id: $id, bookmarked: $bookmarked)
  }
`)

export const REPORT_POST = graphql(`
  mutation REPORT_POST($id: Int!, $reason: String!) {
    reportPost(id: $id, reason: $reason)
  }
`)

export const BOOKMARKS = graphql(`
  query BOOKMARKS($limit: Int!, $page: Int!) {
    getBookmarks(limit: $limit, page: $page) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const REPOST_POST = graphql(`
  mutation REPOST_POST($id: Int!, $comment: String) {
    repostPost(id: $id, comment: $comment) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const VIEW_POSTS = graphql(`
  mutation VIEW_POSTS($ids: [Int!]!) {
    viewPosts(ids: $ids) {
      id
      views
    }
  }
`)

export const SET_LIKE = graphql(`
  mutation SET_LIKE($id: Int!, $liked: Boolean!) {
    setLike(id: $id, liked: $liked) {
      liked
      likesCount
    }
  }
`)

export const COMMENT_FIELDS = graphql(`
  fragment CommentFields on Comment {
    id
    text
    date
    postId
    rootId
    parentId
    editedAt
    deleted
    repliesCount
    mentions {
      login
      user {
        id
      }
    }
    user {
      id
      login
      avatar
    }
    replyTo {
      id
      login
      avatar
    }
  }
`)

export const COMMENTS = graphql(`
  query COMMENTS($postId: Int!, $limit: Int!, $page: Int!) {
    getComments(postId: $postId, limit: $limit, page: $page) {
      ...CommentFields
      replies {
        ...CommentFields
      }
    }
  }
`)

export const COMMENT_REPLIES = graphql(`
  query COMMENT_REPLIES($commentId: Int!, $limit: Int!, $page: Int!) {
    getCommentReplies(commentId: $commentId, limit: $limit, page: $page) {
      ...CommentFields
    }
  }
`)

export const ADD_COMMENT = graphql(`
  mutation ADD_COMMENT($postId: Int!, $text: String!, $replyTo: Int) {
    addComment(postId: $postId, text: $text, replyTo: $replyTo) {
      ...CommentFields
    }
  }
`)

export const EDIT_COMMENT = graphql(`
  mutation EDIT_COMMENT($id: Int!, $text: String!) {
    editComment(id: $id, text: $text) {
      ...CommentFields
    }
  }
`)

export const REMOVE_COMMENT = graphql(`
  mutation REMOVE_COMMENT($id: Int!) {
    removeComment(id: $id)
  }
`)

export const POSTS_BY_COMMUNITY = graphql(`
  query POSTS_BY_COMMUNITY($id: Int!, $limit: Int!, $page: Int!) {
    getCommunityPosts(id: $id, limit: $limit, page: $page) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

export const SUGGESTED_POSTS = graphql(`
  query SUGGESTED_POSTS($id: Int!, $limit: Int!, $page: Int!) {
    getSuggestedPosts(id: $id, limit: $limit, page: $page) {
      id
      description
      mentions {
        login
        user {
          id
        }
      }
      date
      images {
        id
        high
        small
        medium
        original
        originalSize
        width
        height
        saved
        type
      }
      videos {
        id
        title
        file
        fileAv1
        hls
        size
        type
        date
        postId
        saved
      }
      user {
        id
        login
        avatar
      }
      likesCount
      liked
      commentsCount
      editedAt
      pinned
      archived
      views
      repostsCount
      bookmarked
      imageLayout
      repostDeleted
      article {
        id
        title
        cover
        excerpt
      }
      community {
        id
        name
        avatar
      }
      music {
        id
        title
        artist
        file
        size
        user {
          id
          login
        }
      }
      poll {
        ...PostPollFields
      }
      repostOf {
        id
        poll {
          ...PostPollFields
        }
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        user {
          id
          login
          avatar
        }
        images {
          id
          high
          small
          medium
          original
          originalSize
          width
          height
          saved
        }
        videos {
          id
          title
          file
          fileAv1
          hls
          size
          type
          postId
          saved
        }
      }
    }
  }
`)

/** Модерация: посты с открытыми жалобами (только администратор). */
export const REPORTED_POSTS = graphql(`
  query REPORTED_POSTS($limit: Int, $offset: Int) {
    reportedPosts(limit: $limit, offset: $offset) {
      reportsCount
      aiNote
      lastReportAt
      reasons {
        reason
        count
      }
      post {
        id
        description
        mentions {
          login
          user {
            id
          }
        }
        date
        images {
          id
          medium
          original
          originalSize
          width
          height
          small
        }
        videos {
          id
          title
        }
        user {
          id
          login
          avatar
        }
        community {
          id
          name
          avatar
        }
      }
    }
    openReportsCount
  }
`)

export const OPEN_REPORTS_COUNT = graphql(`
  query OPEN_REPORTS_COUNT {
    openReportsCount
  }
`)

export const RESOLVE_POST_REPORTS = graphql(`
  mutation RESOLVE_POST_REPORTS($postId: Int!, $remove: Boolean!) {
    resolvePostReports(postId: $postId, remove: $remove)
  }
`)
