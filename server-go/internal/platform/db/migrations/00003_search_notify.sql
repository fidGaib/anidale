-- +goose Up
-- Поисковый индекс (сервис search) обновляется по уведомлениям базы: любая запись, правка поискового
-- текста или удаление шлёт в канал search строку "<вид>:<id>". Так индекс не зависит от того,
-- какой код поменял строку. Уведомление уходит при фиксации транзакции.

-- +goose StatementBegin
CREATE FUNCTION search_notify() RETURNS trigger AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    PERFORM pg_notify('search', TG_ARGV[0] || ':' || OLD.id);
    RETURN OLD;
  END IF;
  PERFORM pg_notify('search', TG_ARGV[0] || ':' || NEW.id);
  RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER search_user AFTER INSERT OR DELETE OR UPDATE OF login ON "User"
  FOR EACH ROW EXECUTE FUNCTION search_notify('user');
CREATE TRIGGER search_post AFTER INSERT OR DELETE OR UPDATE OF description ON "Post"
  FOR EACH ROW EXECUTE FUNCTION search_notify('post');
CREATE TRIGGER search_music AFTER INSERT OR DELETE OR UPDATE OF title, artist ON "Music"
  FOR EACH ROW EXECUTE FUNCTION search_notify('music');
CREATE TRIGGER search_community AFTER INSERT OR DELETE OR UPDATE OF name, description ON "Community"
  FOR EACH ROW EXECUTE FUNCTION search_notify('community');
CREATE TRIGGER search_anime AFTER INSERT OR DELETE OR UPDATE OF title, "originalTitle" ON "AnimeRelease"
  FOR EACH ROW EXECUTE FUNCTION search_notify('anime');

-- +goose Down
DROP TRIGGER search_user ON "User";
DROP TRIGGER search_post ON "Post";
DROP TRIGGER search_music ON "Music";
DROP TRIGGER search_community ON "Community";
DROP TRIGGER search_anime ON "AnimeRelease";
DROP FUNCTION search_notify();
