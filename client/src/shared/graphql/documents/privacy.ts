import { graphql } from '../gql/gql'

// Чёрный список и приватность. Правила проверяет сервер; клиент только показывает и меняет настройки.

export const PRIVACY_SETTINGS = graphql(`
  query PRIVACY_SETTINGS {
    getPrivacy {
      profile
      friends
      messages
      comments
      showOnline
    }
  }
`)

export const UPDATE_PRIVACY = graphql(`
  mutation UPDATE_PRIVACY($input: PrivacyInput!) {
    updatePrivacy(input: $input) {
      profile
      friends
      messages
      comments
      showOnline
    }
  }
`)

export const PROFILE_ACCESS = graphql(`
  query PROFILE_ACCESS($id: Int!) {
    getProfileAccess(id: $id) {
      userId
      blocked
      blockedByMe
      canView
      canSeeFriends
      canMessage
      canComment
      canBefriend
      showOnline
    }
  }
`)

export const BLACKLIST = graphql(`
  query BLACKLIST($limit: Int, $offset: Int) {
    getBlacklist(limit: $limit, offset: $offset) {
      id
      login
      avatar
    }
  }
`)

export const BLOCK_USER = graphql(`
  mutation BLOCK_USER($userId: Int!) {
    blockUser(userId: $userId) {
      userId
      blocked
      blockedByMe
      canView
      canSeeFriends
      canMessage
      canComment
      canBefriend
      showOnline
    }
  }
`)

export const UNBLOCK_USER = graphql(`
  mutation UNBLOCK_USER($userId: Int!) {
    unblockUser(userId: $userId) {
      userId
      blocked
      blockedByMe
      canView
      canSeeFriends
      canMessage
      canComment
      canBefriend
      showOnline
    }
  }
`)
