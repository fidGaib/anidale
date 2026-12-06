import { graphql } from '../gql/gql'

export const REPORT = graphql(`
  mutation REPORT($targetType: String!, $targetId: Int!, $reason: String!) {
    report(targetType: $targetType, targetId: $targetId, reason: $reason)
  }
`)

export const MODERATION_REPORTS = graphql(`
  query MODERATION_REPORTS($limit: Int, $offset: Int) {
    moderationReports(limit: $limit, offset: $offset) {
      type
      id
      authorId
      authorLogin
      excerpt
      reasons {
        reason
        count
      }
      reportsCount
      lastReportAt
      authorBanned
      aiNote
    }
  }
`)

export const RESOLVE_REPORTS = graphql(`
  mutation RESOLVE_REPORTS($targetType: String!, $targetId: Int!, $action: String!) {
    resolveReports(targetType: $targetType, targetId: $targetId, action: $action)
  }
`)

export const BANNED_USERS = graphql(`
  query BANNED_USERS {
    bannedUsers {
      id
      login
      avatar
      bannedAt
      bannedUntil
      reason
    }
  }
`)

export const BAN_USER = graphql(`
  mutation BAN_USER($userId: Int!, $days: Int!, $reason: String!) {
    banUser(userId: $userId, days: $days, reason: $reason)
  }
`)

export const UNBAN_USER = graphql(`
  mutation UNBAN_USER($userId: Int!) {
    unbanUser(userId: $userId)
  }
`)
