-- +goose Up
-- Аватары по умолчанию раньше были ссылками на картинки ВКонтакте: ссылки протухают, а CSP сайта их не пускает.
-- Такие аватары (и пустые) меняются на свои картинки из клиента (/avatars/default-N.svg), по номеру человека.
UPDATE "User"
SET avatar = '/avatars/default-' || (id % 4 + 1) || '.svg'
WHERE avatar = '' OR avatar LIKE 'https://sun%.userapi.com/%';

-- +goose Down
-- Старые ссылки не восстанавливаются: они уже не работали.
SELECT 1;
