#!/bin/bash
# Ключи внешних сервисов приложения → /etc/anidale/app.env (640 root:anidale, подключён к anidale.service).
# Запуск: ssh -t root@сервер anidale-keys-setup
#
# Сейчас: GigaChat (ИИ-модерация, «Похожее»), вход через ВКонтакте (ID приложения VK ID)
# и через Telegram (токен бота для входа, у бота /setdomain anidale.ru). Ключ авторизации — developers.sber.ru → GigaChat API →
# «Получить ключ» (Authorization key). Ключ вводится скрыто и не выводится на экран.
# Бот администратора для сообщений ИИ-модерации берётся из /etc/anidale/alert.env (anidale-alert-setup).
# Пустой ввод оставляет прежнее значение.
set -euo pipefail
dir=/etc/anidale
env=$dir/app.env
ca=$dir/russian_trusted_root_ca.pem
install -d -m 750 -o root -g anidale "$dir"

get() { [ -f "$env" ] && grep -E "^$1=" "$env" | tail -1 | cut -d= -f2- || true; }

# Корневой сертификат НУЦ Минцифры: им подписаны серверы GigaChat. Только для клиента GigaChat,
# в системное хранилище не добавляется.
if [ ! -s "$ca" ]; then
  tmp=$(mktemp)
  curl -fsS --max-time 30 -o "$tmp" https://gu-st.ru/content/lending/russian_trusted_root_ca_pem.crt
  if ! openssl x509 -in "$tmp" -noout -subject 2>/dev/null | grep -q "Russian Trusted Root CA"; then
    rm -f "$tmp"; echo "Скачанный файл — не сертификат Russian Trusted Root CA"; exit 1
  fi
  install -m 644 "$tmp" "$ca"; rm -f "$tmp"
  echo "Сертификат НУЦ Минцифры: $ca"
fi

key=$(get GIGACHAT_AUTH_KEY)
read -rsp "Ключ авторизации GigaChat (Enter — оставить${key:+ прежний}): " input; echo
input=$(printf '%s' "$input" | tr -d '[:space:]')
if [ -n "$input" ]; then
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 20 --cacert "$ca" \
    -H "Authorization: Basic $input" -H "RqUID: $(cat /proc/sys/kernel/random/uuid)" \
    -H 'Content-Type: application/x-www-form-urlencoded' -d 'scope=GIGACHAT_API_PERS' \
    https://ngw.devices.sberbank.ru:9443/api/v2/oauth)
  [ "$code" = 200 ] || { echo "GigaChat не принял ключ (HTTP $code). Скопируйте Authorization key целиком."; exit 1; }
  key=$input
  echo "Ключ GigaChat подходит."
fi

vk=$(get VK_CLIENT_ID)
read -rp "ID приложения VK ID (id.vk.com → Приложения; Enter — ${vk:-пропустить}): " input
input=$(printf '%s' "$input" | tr -d '[:space:]')
if [ -n "$input" ]; then
  [[ "$input" =~ ^[0-9]+$ ]] || { echo "ID приложения — число"; exit 1; }
  vk=$input
fi

login_bot=$(get TELEGRAM_LOGIN_BOT_TOKEN)
read -rsp "Токен бота для входа через Telegram (Enter — ${login_bot:+оставить прежний}${login_bot:-пропустить}): " input; echo
input=$(printf '%s' "$input" | tr -d '[:space:]')
if [ -n "$input" ]; then
  [[ "$input" =~ ^[0-9]+:[A-Za-z0-9_-]{30,}$ ]] || { echo "Это не похоже на токен (вид: 123456789:AA...)"; exit 1; }
  me=$(curl -s --max-time 15 "https://api.telegram.org/bot${input}/getMe")
  grep -q '"ok":true' <<<"$me" || { echo "Telegram не принял токен"; exit 1; }
  echo "Бот для входа: @$(python3 -c 'import json,sys; print(json.load(sys.stdin)["result"]["username"])' <<<"$me") — не забудьте /setdomain anidale.ru у @BotFather"
  login_bot=$input
fi

bot=""; chat=""
if [ -f $dir/alert.env ]; then
  bot=$(grep -E '^TELEGRAM_BOT_TOKEN=' $dir/alert.env | cut -d= -f2- || true)
  chat=$(grep -E '^TELEGRAM_CHAT_ID=' $dir/alert.env | cut -d= -f2- || true)
fi
[ -n "$bot" ] || echo "Бот Telegram не настроен (anidale-alert-setup) — сообщений о нарушениях не будет, жалобы ИИ появятся в админке."

umask 027
{
  echo "# Создано anidale-keys-setup $(date -I). Не редактируйте вручную — запустите скрипт ещё раз."
  if [ -n "$key" ]; then printf 'GIGACHAT_AUTH_KEY=%s\nGIGACHAT_CA_FILE=%s\n' "$key" "$ca"; fi
  if [ -n "$bot" ]; then printf 'TELEGRAM_BOT_TOKEN=%s\nTELEGRAM_CHAT_ID=%s\n' "$bot" "$chat"; fi
  if [ -n "$vk" ]; then printf 'VK_CLIENT_ID=%s\n' "$vk"; fi
  if [ -n "$login_bot" ]; then printf 'TELEGRAM_LOGIN_BOT_TOKEN=%s\n' "$login_bot"; fi
} > "$env.new"
chown root:anidale "$env.new"; chmod 640 "$env.new"; mv "$env.new" "$env"
echo "Сохранено в $env"

systemctl restart anidale
sleep 3
if journalctl -u anidale --since "-15 sec" --no-pager | grep -q "ИИ-модерация включена"; then
  echo "Готово: ИИ-модерация включена."
else
  echo "Сервер перезапущен; строки «ИИ-модерация включена» в журнале нет — проверьте: journalctl -u anidale -n 50"
fi
