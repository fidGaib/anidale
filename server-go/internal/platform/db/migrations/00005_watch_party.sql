-- +goose Up
-- Совместный просмотр: комната с кодом-приглашением. Состояние плеера (серия, позиция, пауза)
-- хранится в комнате, участники получают изменения по WebSocket. Комнаты без движения дольше суток удаляются.
CREATE TABLE "WatchParty" (
    "code"      TEXT PRIMARY KEY,
    "hostId"    INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "releaseId" INTEGER NOT NULL REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    "episodeId" INTEGER NOT NULL REFERENCES "AnimeEpisode"("id") ON DELETE CASCADE,
    "position"  DOUBLE PRECISION NOT NULL DEFAULT 0,
    "paused"    BOOLEAN NOT NULL DEFAULT true,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE "WatchPartyMember" (
    "code"     TEXT NOT NULL REFERENCES "WatchParty"("code") ON DELETE CASCADE,
    "userId"   INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "joinedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY ("code", "userId")
);

-- +goose Down
DROP TABLE "WatchPartyMember";
DROP TABLE "WatchParty";
