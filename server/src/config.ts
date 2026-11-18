import path from 'node:path'

/**
 * Где лежат загруженные файлы. По умолчанию `storage` рядом с сервером.
 * STORAGE_DIR задаётся на проде, когда файлы вынесены на отдельный диск или том.
 */
export const storagePath = path.resolve(process.env.STORAGE_DIR?.trim() || './storage')
