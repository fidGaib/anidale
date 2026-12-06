#!/bin/bash
# Уведомление в Telegram: anidale-alert.sh "текст" или anidale-alert.sh --unit <служба>.
# Бот и чат — в /etc/anidale/alert.env (права 600):
#   TELEGRAM_BOT_TOKEN=123456:ABC...   (токен от @BotFather)
#   TELEGRAM_CHAT_ID=123456789         (ваш id: напишите боту, затем откройте
#                                       https://api.telegram.org/bot<токен>/getUpdates)
# Без настроек сообщение только пишется в журнал (journalctl -t anidale-alert).
# Одинаковое сообщение — не чаще раза в 30 минут, чтобы не засыпать чат (ANIDALE_ALERT_FORCE=1 — без этого ограничения).
set -u
# --unit <служба> — сбой службы: текст с концом её журнала (вызывает anidale-alert@.service)
if [ "${1:-}" = "--unit" ]; then
  text="Сбой службы ${2:-?}
$(journalctl -u "${2:-}" -n 8 --no-pager -o cat 2>/dev/null | cut -c1-200)"
else
  text="${1:-?}"
fi
logger -t anidale-alert -- "$text"
[ -f /etc/anidale/alert.env ] && . /etc/anidale/alert.env
[ -n "${TELEGRAM_BOT_TOKEN:-}" ] && [ -n "${TELEGRAM_CHAT_ID:-}" ] || exit 0

state=/run/anidale-alert
mkdir -p "$state"
key="$state/$(printf '%s' "$text" | head -c 200 | md5sum | cut -c1-16)"
if [ -z "${ANIDALE_ALERT_FORCE:-}" ] && [ -f "$key" ] && [ $(( $(date +%s) - $(stat -c %Y "$key") )) -lt 1800 ]; then
  exit 0
fi
touch "$key"
curl -s --max-time 15 -o /dev/null "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/sendMessage" \
  --data-urlencode "chat_id=${TELEGRAM_CHAT_ID}" \
  --data-urlencode "text=⚠️ $(hostname): ${text}" || logger -t anidale-alert "не удалось отправить в Telegram"
