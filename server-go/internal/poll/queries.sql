-- Запросы опросов. После правки: sqlc generate (код — в polldb).

-- ---------- Создание ----------

-- name: InsertPoll :one
INSERT INTO "Poll" ("postId", question, anonymous, multiple, "endsAt")
VALUES (sqlc.arg(post_id)::int, sqlc.arg(question)::text, sqlc.arg(anonymous)::boolean, sqlc.arg(multiple)::boolean,
        sqlc.narg(ends_at)::timestamp)
RETURNING id;

-- name: InsertOption :exec
INSERT INTO "PollOption" ("pollId", position, text)
VALUES (sqlc.arg(poll_id)::int, sqlc.arg(position)::int, sqlc.arg(text)::text);

-- ---------- Чтение ----------

-- name: PollsByPosts :many
SELECT p.id, p."postId", p.question, p.anonymous, p.multiple, p."endsAt",
       (SELECT count(*) FROM "PollBallot" b WHERE b."pollId" = p.id)::int AS voters
FROM "Poll" p WHERE p."postId" = ANY(sqlc.arg(post_ids)::int[]);

-- name: OptionsOf :many
SELECT o.id, o."pollId", o.text,
       (SELECT count(*) FROM "PollVote" v WHERE v."optionId" = o.id)::int AS votes
FROM "PollOption" o WHERE o."pollId" = ANY(sqlc.arg(poll_ids)::int[])
ORDER BY o."pollId", o.position;

-- name: ViewerVotes :many
SELECT v."pollId", v."optionId" FROM "PollVote" v
WHERE v."userId" = sqlc.arg(viewer)::int AND v."pollId" = ANY(sqlc.arg(poll_ids)::int[])
ORDER BY v."optionId";

-- name: PollByID :one
SELECT id, "postId", anonymous, multiple, "endsAt" FROM "Poll" WHERE id = $1;

-- name: OptionByID :one
SELECT o.id, o."pollId", p."postId", p.anonymous FROM "PollOption" o JOIN "Poll" p ON p.id = o."pollId"
WHERE o.id = $1;

-- name: OptionIDs :many
SELECT id FROM "PollOption" WHERE "pollId" = $1;

-- Проголосовавшие за вариант, последние сверху.
-- name: OptionVoters :many
SELECT u.id, u.login, u.avatar FROM "PollVote" v
JOIN "PollBallot" b ON b."pollId" = v."pollId" AND b."userId" = v."userId"
JOIN "User" u ON u.id = v."userId"
WHERE v."optionId" = sqlc.arg(option_id)::int
ORDER BY b.date DESC, u.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- ---------- Голос ----------

-- Бюллетень: 0 строк — человек уже голосовал (первичный ключ (опрос, человек)).
-- name: InsertBallot :execrows
INSERT INTO "PollBallot" ("pollId", "userId") VALUES (sqlc.arg(poll_id)::int, sqlc.arg(user_id)::int)
ON CONFLICT DO NOTHING;

-- name: InsertVote :exec
INSERT INTO "PollVote" ("pollId", "userId", "optionId")
VALUES (sqlc.arg(poll_id)::int, sqlc.arg(user_id)::int, sqlc.arg(option_id)::int);

-- Отмена голоса: варианты удаляются вместе с бюллетенем.
-- name: DeleteBallot :execrows
DELETE FROM "PollBallot" WHERE "pollId" = sqlc.arg(poll_id)::int AND "userId" = sqlc.arg(user_id)::int;
