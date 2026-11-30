export type ProfileData = {
  login?: string | null
  avatar?: string | null
  status?: string | null
  city?: string | null
  work?: string | null
  education?: string | null
  about?: string | null
  website?: string | null
  birthDate?: unknown
  backgroundImage?: string | null
}

export type SectionId = 'profile' | 'photos' | 'account' | 'security' | 'notifications' | 'privacy' | 'blacklist'
