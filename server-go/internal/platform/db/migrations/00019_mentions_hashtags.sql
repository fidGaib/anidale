-- +goose Up
-- Упоминания @логин и хэштеги #тег. Сервер разбирает текст записи при создании и правке
-- (internal/post/marks.go) и хранит результат здесь: лента по тегу ищет по индексу, клиент получает,
-- какой логин в тексте — какой человек.

-- Теги записи в нижнем регистре; при правке набор заменяется целиком.
CREATE TABLE "PostTag" (
  "postId" integer NOT NULL REFERENCES "Post"(id) ON DELETE CASCADE,
  tag      text    NOT NULL,
  PRIMARY KEY (tag, "postId")
);
CREATE INDEX "PostTag_postId_idx" ON "PostTag" ("postId");

-- Упомянутые в записи. login — как написано в тексте (в нижнем регистре): по нему клиент делает ссылку,
-- даже если человек потом сменил логин. Строка не удаляется, когда упоминание убрали правкой, а становится
-- неактивной: notified помнит, что уведомление уже ушло, и вернувшееся упоминание не уведомит второй раз.
-- notified = false у активной строки — запись ещё не видна упомянутому (архив, предложка, закрытое
-- сообщество); уведомление уйдёт, когда она станет видна (одобрение, возврат из архива).
CREATE TABLE "PostMention" (
  "postId"  integer NOT NULL REFERENCES "Post"(id) ON DELETE CASCADE,
  "userId"  integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE,
  login     text    NOT NULL,
  active    boolean NOT NULL DEFAULT true,
  notified  boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("postId", "userId")
);
CREATE INDEX "PostMention_userId_idx" ON "PostMention" ("userId");

-- Упомянутые в комментарии (комментарии не правятся, уведомление уходит сразу).
CREATE TABLE "CommentMention" (
  "commentId" integer NOT NULL REFERENCES "Comment"(id) ON DELETE CASCADE,
  "userId"    integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE,
  login       text    NOT NULL,
  PRIMARY KEY ("commentId", "userId")
);
CREATE INDEX "CommentMention_userId_idx" ON "CommentMention" ("userId");

-- Логин из упоминания ищется без учёта регистра, подсказка при наборе @ — по началу логина.
CREATE INDEX "User_login_lower_idx" ON "User" (lower(login) text_pattern_ops);

-- +goose Down
DROP INDEX IF EXISTS "User_login_lower_idx";
DROP TABLE "CommentMention";
DROP TABLE "PostMention";
DROP TABLE "PostTag";
