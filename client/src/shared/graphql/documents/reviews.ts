import { graphql } from '../gql/gql'

export const ANIME_REVIEW_FIELDS = graphql(`
  fragment AnimeReviewFields on AnimeReview {
    id
    releaseId
    score
    text
    spoiler
    createdAt
    updatedAt
    likes
    liked
    author {
      id
      login
      avatar
    }
  }
`)

export const ANIME_REVIEWS = graphql(`
  query ANIME_REVIEWS($releaseId: Int!, $sort: String, $limit: Int, $offset: Int) {
    animeRelease(id: $releaseId) {
      id
      reviewsCount
      myReview {
        ...AnimeReviewFields
      }
      reviews(sort: $sort, limit: $limit, offset: $offset) {
        ...AnimeReviewFields
      }
    }
  }
`)

export const SAVE_ANIME_REVIEW = graphql(`
  mutation SAVE_ANIME_REVIEW($input: AnimeReviewInput!) {
    saveAnimeReview(input: $input) {
      ...AnimeReviewFields
    }
  }
`)

export const DELETE_ANIME_REVIEW = graphql(`
  mutation DELETE_ANIME_REVIEW($id: Int!) {
    deleteAnimeReview(id: $id)
  }
`)

export const LIKE_ANIME_REVIEW = graphql(`
  mutation LIKE_ANIME_REVIEW($id: Int!, $like: Boolean!) {
    likeAnimeReview(id: $id, like: $like) {
      id
      likes
      liked
    }
  }
`)
