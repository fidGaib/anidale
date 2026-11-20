import { describe, expect, it } from 'vitest'

import { databaseUrl } from '@/db/db'

describe('размер пула соединений с базой', () => {
  it('добавляет connection_limit из DB_POOL_SIZE', () => {
    expect(databaseUrl('postgresql://u:p@localhost:5432/db?schema=public', '40')).toBe(
      'postgresql://u:p@localhost:5432/db?schema=public&connection_limit=40',
    )
    expect(databaseUrl('postgresql://localhost/db', '20')).toBe('postgresql://localhost/db?connection_limit=20')
  })

  it('не трогает адрес без DB_POOL_SIZE, с неверным значением или своим connection_limit', () => {
    const link = 'postgresql://localhost/db?connection_limit=5'
    expect(databaseUrl(link, '40')).toBe(link)
    expect(databaseUrl('postgresql://localhost/db', undefined)).toBe('postgresql://localhost/db')
    expect(databaseUrl('postgresql://localhost/db', 'много')).toBe('postgresql://localhost/db')
  })
})
