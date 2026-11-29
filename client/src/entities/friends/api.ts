import { gql, TypedDocumentNode } from '@apollo/client'

/**
 * Запросы страницы «Друзья». Описаны здесь, а не в shared/graphql/documents, чтобы не перегенерировать
 * общий gql.ts ради пары полей: типы ответа заданы вручную и совпадают со схемой сервера.
 */

export interface FriendUser {
  id: number
  login: string
  avatar: string
  status?: string | null
  city?: string | null
}

/** Отношение зрителя к человеку, как его отдаёт сервер в FriendState.status. */
export type Relation = 'FRIEND' | 'SUBSCRIBED' | 'SUBSCRIBER' | 'NONE'

interface PageVars {
  id: number
  limit?: number
  offset?: number
}

export const FRIENDS_PAGE: TypedDocumentNode<{ getFriends: FriendUser[] }, PageVars> = gql`
  query FRIENDS_PAGE($id: Int!, $limit: Int, $offset: Int) {
    getFriends(id: $id, limit: $limit, offset: $offset) {
      id
      login
      avatar
      status
      city
    }
  }
`

export const SUBSCRIBERS_PAGE: TypedDocumentNode<{ getSubscribers: FriendUser[] }, PageVars> = gql`
  query SUBSCRIBERS_PAGE($id: Int!, $limit: Int, $offset: Int) {
    getSubscribers(id: $id, limit: $limit, offset: $offset) {
      id
      login
      avatar
      status
      city
    }
  }
`

export const SUBSCRIPTIONS_PAGE: TypedDocumentNode<{ getSubscriptions: FriendUser[] }, PageVars> = gql`
  query SUBSCRIPTIONS_PAGE($id: Int!, $limit: Int, $offset: Int) {
    getSubscriptions(id: $id, limit: $limit, offset: $offset) {
      id
      login
      avatar
      status
      city
    }
  }
`

export const PEOPLE_PAGE: TypedDocumentNode<
  { getUsers: FriendUser[] },
  { limit?: number; offset?: number; search?: string | null }
> = gql`
  query PEOPLE_PAGE($limit: Int, $offset: Int, $search: String) {
    getUsers(limit: $limit, offset: $offset, search: $search) {
      id
      login
      avatar
      status
      city
    }
  }
`

type Ids = { id: number }[]

/**
 * Кто кем приходится зрителю: друзья, исходящие и входящие заявки, кто из друзей в сети, и счётчики.
 * Сервер отдаёт не больше 100 человек за раз — для кнопок в общем списке этого хватает.
 */
export const FRIENDS_OVERVIEW: TypedDocumentNode<
  {
    getFriendState: { friendsCount: number; subscribersCount: number; subscriptionsCount: number }
    friends: Ids
    subscriptions: Ids
    subscribers: Ids
    online: Ids
  },
  { id: number }
> = gql`
  query FRIENDS_OVERVIEW($id: Int!) {
    getFriendState(id: $id) {
      friendsCount
      subscribersCount
      subscriptionsCount
    }
    friends: getFriends(id: $id, limit: 100) {
      id
    }
    subscriptions: getSubscriptions(id: $id, limit: 100) {
      id
    }
    subscribers: getSubscribers(id: $id, limit: 100) {
      id
    }
    online: getFriendsOnline(id: $id, limit: 100) {
      id
    }
  }
`
