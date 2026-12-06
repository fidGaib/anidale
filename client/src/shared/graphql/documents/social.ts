import { graphql } from '../gql/gql'

export const SOCIAL_CONFIG = graphql(`
  query SOCIAL_CONFIG {
    socialConfig {
      vk
      telegramBotId
    }
  }
`)

export const LOGIN_METHODS = graphql(`
  query LOGIN_METHODS {
    loginMethods {
      hasPassword
      linked {
        provider
        name
        linkedAt
      }
    }
  }
`)

export const TELEGRAM_AUTH = graphql(`
  mutation TELEGRAM_AUTH($data: String!, $link: Boolean!, $consent: Boolean!) {
    telegramAuth(data: $data, link: $link, consent: $consent) {
      id
      login
      avatar
      email
      isActivated
      totpTicket
    }
  }
`)

export const UNLINK_ACCOUNT = graphql(`
  mutation UNLINK_ACCOUNT($provider: String!) {
    unlinkAccount(provider: $provider)
  }
`)
