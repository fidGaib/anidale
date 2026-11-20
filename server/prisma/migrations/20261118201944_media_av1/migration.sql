-- AlterTable
ALTER TABLE "AnimeEpisode" ADD COLUMN     "transcode" TEXT NOT NULL DEFAULT 'pending',
ADD COLUMN     "videoAv1" TEXT NOT NULL DEFAULT '';

-- AlterTable
ALTER TABLE "Video" ADD COLUMN     "fileAv1" TEXT NOT NULL DEFAULT '',
ADD COLUMN     "transcode" TEXT NOT NULL DEFAULT 'pending';

-- CreateIndex
CREATE INDEX "AnimeEpisode_transcode_idx" ON "AnimeEpisode"("transcode");

-- CreateIndex
CREATE INDEX "Video_transcode_idx" ON "Video"("transcode");
