import { graphql } from '../gql/gql'

// Упоминания @логин и хэштеги #тег: лента по тегу и подсказка при наборе @.

export const POSTS_BY_TAG = graphql(`
  query POSTS_BY_TAG($tag: String!, $limit: Int!, $page: Int!) {
    getPostsByTag(tag: $tag, limit: $limit, page: $page) {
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
      repostOf {
        id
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

export const MENTION_SUGGESTIONS = graphql(`
  query MENTION_SUGGESTIONS($search: String!, $limit: Int) {
    mentionSuggestions(search: $search, limit: $limit) {
      id
      login
      avatar
    }
  }
`)
