import { graphql } from '../gql/gql'

// Безопасность аккаунта: активные сеансы и удаление аккаунта.

export const SESSIONS = graphql(`
  query SESSIONS {
    sessions {
      id
      browser
      os
      mobile
      ip
      createdAt
      lastActiveAt
      current
    }
  }
`)

export const END_SESSION = graphql(`
  mutation END_SESSION($id: Int!) {
    endSession(id: $id)
  }
`)

export const END_OTHER_SESSIONS = graphql(`
  mutation END_OTHER_SESSIONS {
    endOtherSessions
  }
`)

export const DELETE_ACCOUNT = graphql(`
  mutation DELETE_ACCOUNT($pass: String!) {
    deleteAccount(pass: $pass)
  }
`)
