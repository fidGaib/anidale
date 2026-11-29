-- +goose Up
-- Опросы в записях (как во ВКонтакте): вопрос, от 2 до 10 вариантов, анонимный или открытый,
-- один или несколько ответов, необязательная дата окончания.
-- Один человек — один бюллетень на опрос ("PollBallot", первичный ключ (опрос, человек)): два одновременных
-- голоса одного человека упираются в этот ключ, второй получает отказ. Выбранные варианты бюллетеня —
-- "PollVote"; отмена голоса удаляет бюллетень вместе с вариантами.
CREATE TABLE "Poll" (
  id          SERIAL PRIMARY KEY,
  "postId"    integer NOT NULL UNIQUE REFERENCES "Post"(id) ON DELETE CASCADE,
  question    text NOT NULL,
  anonymous   boolean NOT NULL DEFAULT false,
  multiple    boolean NOT NULL DEFAULT false,
  "endsAt"    TIMESTAMP(3),
  "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE "PollOption" (
  id       SERIAL PRIMARY KEY,
  "pollId" integer NOT NULL REFERENCES "Poll"(id) ON DELETE CASCADE,
  position integer NOT NULL,
  text     text NOT NULL,
  UNIQUE ("pollId", position),
  -- для составного внешнего ключа голоса: вариант обязан принадлежать тому же опросу
  UNIQUE ("pollId", id)
);

CREATE TABLE "PollBallot" (
  "pollId" integer NOT NULL REFERENCES "Poll"(id) ON DELETE CASCADE,
  "userId" integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE,
  date     TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY ("pollId", "userId")
);

CREATE TABLE "PollVote" (
  "pollId"   integer NOT NULL,
  "userId"   integer NOT NULL,
  "optionId" integer NOT NULL,
  PRIMARY KEY ("pollId", "userId", "optionId"),
  FOREIGN KEY ("pollId", "userId") REFERENCES "PollBallot"("pollId", "userId") ON DELETE CASCADE,
  FOREIGN KEY ("pollId", "optionId") REFERENCES "PollOption"("pollId", id) ON DELETE CASCADE
);
-- список проголосовавших за вариант
CREATE INDEX "PollVote_optionId_idx" ON "PollVote" ("optionId");

-- +goose Down
DROP TABLE "PollVote";
DROP TABLE "PollBallot";
DROP TABLE "PollOption";
DROP TABLE "Poll";
