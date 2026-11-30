import { graphql } from '../gql/gql'

/** Опрос записи: варианты, итоги и выбор текущего пользователя. */
export const POST_POLL_FIELDS = graphql(`
  fragment PostPollFields on Poll {
    id
    postId
    question
    anonymous
    multiple
    endsAt
    closed
    votersCount
    myVotes
    options {
      id
      text
      votes
    }
  }
`)

export const VOTE_POLL = graphql(`
  mutation VOTE_POLL($pollId: Int!, $optionIds: [Int!]!) {
    votePoll(pollId: $pollId, optionIds: $optionIds) {
      ...PostPollFields
    }
  }
`)

export const RETRACT_POLL_VOTE = graphql(`
  mutation RETRACT_POLL_VOTE($pollId: Int!) {
    retractPollVote(pollId: $pollId) {
      ...PostPollFields
    }
  }
`)

export const POLL_VOTERS = graphql(`
  query POLL_VOTERS($optionId: Int!, $limit: Int, $offset: Int) {
    pollVoters(optionId: $optionId, limit: $limit, offset: $offset) {
      id
      login
      avatar
    }
  }
`)
