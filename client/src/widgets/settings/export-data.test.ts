import { describe, expect, it } from 'vitest'

import { fileNameOf } from './export-data'

describe('выгрузка данных: имя файла', () => {
  it('берётся из Content-Disposition', () => {
    expect(fileNameOf('attachment; filename="anidale-7-2026-12-06.zip"', 'x.zip')).toBe('anidale-7-2026-12-06.zip')
  })
  it('без заголовка — запасное', () => {
    expect(fileNameOf(null, 'x.zip')).toBe('x.zip')
  })
})
