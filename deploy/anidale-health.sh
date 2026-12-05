#!/bin/bash
# Проверка каждые 10 минут (anidale-health.timer): сайт снаружи, диск, сертификат, бэкап.
# О проблеме сообщает anidale-alert.sh; повтор того же сообщения — не чаще раза в 30 минут.
set -u
alert=/usr/local/bin/anidale-alert.sh
site=https://anidale.ru

code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 "$site/" || echo 000)
[ "$code" = 200 ] || $alert "Сайт отвечает $code ($site)"

api=$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 "$site/healthz" || echo 000)
[ "$api" = 200 ] || $alert "Сервер приложения: /healthz отвечает $api"

used=$(df --output=pcent / | tail -1 | tr -dc 0-9)
[ "${used:-0}" -lt 85 ] || $alert "Диск заполнен на ${used}%"

end=$(echo | openssl s_client -servername anidale.ru -connect 127.0.0.1:443 2>/dev/null | openssl x509 -noout -enddate 2>/dev/null | cut -d= -f2)
if [ -n "$end" ]; then
  days=$(( ($(date -d "$end" +%s) - $(date +%s)) / 86400 ))
  [ "$days" -ge 14 ] || $alert "Сертификат истекает через $days дн."
fi

# Последний бэкап не старше двух суток
last=$(ls -t /var/backups/anidale/anidale-*.dump 2>/dev/null | head -1)
if [ -z "$last" ] || [ $(( $(date +%s) - $(stat -c %Y "$last") )) -gt 172800 ]; then
  $alert "Нет свежего бэкапа базы (больше 2 суток)"
fi
exit 0
