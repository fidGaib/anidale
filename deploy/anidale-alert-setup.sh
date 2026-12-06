#!/bin/bash
# Подключение бота Telegram для уведомлений о сбоях (anidale-alert.sh).
# Запуск: ssh -t root@сервер anidale-alert-setup
# Перед запуском: создайте бота у @BotFather и напишите ему любое сообщение (например, /start).
# Токен вводится скрыто и сохраняется только в /etc/anidale/alert.env (права 600).
set -euo pipefail
env=/etc/anidale/alert.env

read -rsp "Токен бота от @BotFather: " token; echo
token=$(printf '%s' "$token" | tr -d '[:space:]')
[[ "$token" =~ ^[0-9]+:[A-Za-z0-9_-]{30,}$ ]] || { echo "Это не похоже на токен (вид: 123456789:AA...)"; exit 1; }

me=$(curl -s --max-time 15 "https://api.telegram.org/bot${token}/getMe")
if ! grep -q '"ok":true' <<<"$me"; then
  echo "Telegram не принял токен. Проверьте, что скопировали его целиком."; exit 1
fi
bot=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["result"]["username"])' <<<"$me")
echo "Бот найден: @$bot"

chat=""
for attempt in 1 2 3 4 5 6; do
  upd=$(curl -s --max-time 15 "https://api.telegram.org/bot${token}/getUpdates")
  chat=$(python3 - "$upd" <<'EOF'
import json, sys
data = json.loads(sys.argv[1])
ids = [u[k]["chat"]["id"] for u in data.get("result", []) for k in ("message", "my_chat_member", "channel_post") if k in u]
print(ids[-1] if ids else "")
EOF
)
  [ -n "$chat" ] && break
  [ "$attempt" = 1 ] && echo "Напишите боту @$bot любое сообщение в Telegram — жду..."
  sleep 10
done
[ -n "$chat" ] || { echo "Сообщение боту не пришло за минуту. Напишите @$bot и запустите скрипт ещё раз."; exit 1; }

install -d -m 750 -o root -g anidale /etc/anidale  # приложение читает отсюда fcm.json
umask 077
printf 'TELEGRAM_BOT_TOKEN=%s\nTELEGRAM_CHAT_ID=%s\n' "$token" "$chat" > "$env"
chmod 600 "$env"
echo "Сохранено в $env (чат $chat)"

ANIDALE_ALERT_FORCE=1 /usr/local/bin/anidale-alert.sh "Уведомления AniDale подключены ✅ Сюда придут сбои служб, бэкапа, сайта, диска и сертификата."
echo "Тестовое сообщение отправлено — проверьте Telegram."
