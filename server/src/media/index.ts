import { storagePath } from '@/config'

import { TranscodeWorker } from './transcode-worker'

/** Один воркер на процесс: запускается в index.ts, загрузки только будят его через nudge(). */
export const transcodeWorker = new TranscodeWorker({ storagePath })
