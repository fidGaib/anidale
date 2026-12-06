#!/usr/bin/env bash
# Первичная настройка чистого Ubuntu 24.04 под anidale.ru (запуск от root, можно повторять).
#   git clone https://github.com/fidGaib/anidale /srv/anidale && bash /srv/anidale/deploy/bootstrap.sh
# Отдельные шаги: bash deploy/bootstrap.sh cert   — сертификат Let's Encrypt (когда DNS указывает на сервер)
#                 bash deploy/bootstrap.sh update — git pull, сборка и перезапуск
# Лог целиком: /root/bootstrap.log. Секреты (.env) создаются один раз и больше не перезаписываются.
set -Eeuo pipefail

APP=/srv/anidale
DOMAIN=anidale.ru
GO_VERSION=1.27.4
BUCKET_URL=https://1afcb258-7a03-433e-8641-276d401f6a9a.selstorage.ru
LOG=/root/bootstrap.log
export DEBIAN_FRONTEND=noninteractive
export PATH=/usr/local/go/bin:/root/.cargo/bin:$PATH
# Модули Go: proxy.golang.org из России доступен не всегда
# «|» — переходить к следующему зеркалу при любой ошибке сети, а не только при 404
export GOPROXY='https://goproxy.cn|https://goproxy.io|https://proxy.golang.org|direct'
export GOTOOLCHAIN=local

exec > >(tee -a "$LOG") 2>&1
step() { printf '\n==== %s ====\n' "$*"; }
trap 'echo; echo "ОШИБКА в строке $LINENO. Подробности: tail -n 40 $LOG"' ERR

swap() {
  if ! swapon --show | grep -q /swapfile; then
    step "swap 4 ГБ"
    fallocate -l 4G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
    grep -q /swapfile /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
  fi
}

packages() {
  step "пакеты"
  apt-get update -q
  apt-get install -y -q nginx postgresql redis-server ffmpeg certbot git build-essential pkg-config curl ca-certificates openssl
  if ! /usr/local/go/bin/go version 2>/dev/null | grep -q "go$GO_VERSION "; then
    step "Go $GO_VERSION"
    # go.dev из России открывается не везде — пробуем зеркала по очереди
    local got=""
    for base in https://dl.google.com/go https://golang.google.cn/dl https://go.dev/dl; do
      if curl -fsSL --max-time 300 "$base/go$GO_VERSION.linux-amd64.tar.gz" -o /tmp/go.tgz; then got=1; break; fi
    done
    [ -n "$got" ] || { echo "не удалось скачать Go"; exit 1; }
    rm -rf /usr/local/go && tar -C /usr/local -xzf /tmp/go.tgz && rm /tmp/go.tgz
  fi
  if ! command -v node >/dev/null || ! node -v | grep -q '^v22\.'; then
    step "Node 22"
    # Готовый архив с nodejs.org, при недоступности — зеркало npmmirror
    local name="" nbase=""
    for nbase in https://nodejs.org/dist/latest-v22.x https://npmmirror.com/mirrors/node/latest-v22.x; do
      name=$(curl -fsSL --max-time 30 "$nbase/SHASUMS256.txt" | grep -o 'node-v22[^ ]*-linux-x64\.tar\.xz' | head -n 1) || name=""
      if [ -n "$name" ] && curl -fsSL --max-time 300 "$nbase/$name" -o /tmp/node.txz; then break; fi
      name=""
    done
    [ -n "$name" ] || { echo "не удалось скачать Node 22"; exit 1; }
    rm -rf /usr/local/node && mkdir -p /usr/local/node
    tar -C /usr/local/node --strip-components=1 -xJf /tmp/node.txz && rm /tmp/node.txz
    ln -sf /usr/local/node/bin/node /usr/local/bin/node
    ln -sf /usr/local/node/bin/npm /usr/local/bin/npm
    ln -sf /usr/local/node/bin/npx /usr/local/bin/npx
  fi
  if ! command -v cargo >/dev/null; then
    step "Rust"
    curl -fsSL https://sh.rustup.rs | sh -s -- -y --profile minimal
  fi
}

user_and_dirs() {
  id anidale >/dev/null 2>&1 || useradd --system --create-home --shell /usr/sbin/nologin anidale
  mkdir -p "$APP/storage" "$APP/search/index"
  chown -R anidale:anidale "$APP/storage" "$APP/search/index"
  # поиск пересоздаёт папку индекса сам — ему нужна запись в родительский каталог (только сам каталог, не исходники)
  chown anidale:anidale "$APP/search"
  # nginx (www-data) читает собранный клиент, иконки и файлы
  chmod o+x "$APP" "$APP/client" "$APP/client/public" 2>/dev/null || true
}

code() {
  step "код"
  git config --global --add safe.directory "$APP"
  git -C "$APP" pull --ff-only
}

build() {
  step "сборка сервера (Go)"
  # Зеркала модулей иногда обрывают соединение — докачиваем до 5 раз (скачанное не теряется)
  local i
  for i in 1 2 3 4 5; do
    (cd "$APP/server-go" && go mod download) && break
    echo "модули Go: попытка $i не удалась, повтор через 10 с"; sleep 10
  done
  (cd "$APP/server-go" && go build -o bin/anidale ./cmd/anidale)
  for svc in media search render; do
    step "сборка $svc (Rust, это долго)"
    (cd "$APP/$svc" && CARGO_BUILD_JOBS=2 cargo build --release -q)
  done
  step "сборка клиента"
  # Публичные файлы клиент берёт прямо из бакета, только если бакет настроен у сервера (S3_PUBLIC_URL в .env);
  # иначе всё идёт через /storage этого же сервера
  local public_url=""
  public_url=$(grep -E '^S3_PUBLIC_URL=' "$APP/server-go/.env" 2>/dev/null | cut -d= -f2- | tr -d '"' || true)
  printf 'VITE_API_URL=https://%s\nVITE_STATIC_URL=\nVITE_PUBLIC_STORAGE_URL=%s\n' "$DOMAIN" "$public_url" \
    > "$APP/client/.env.production"
  echo "файлы для клиента: ${public_url:-с этого сервера (/storage)}"
  # Типы GraphQL (src/shared/graphql/gql) не хранятся в git: генерируем из схемы сервера, без запущенного API
  (cd "$APP/client" && npm ci --no-audit --no-fund \
    && API_URL='../server-go/graph/schema/*.graphqls' npm run codegen:once \
    && npm run build)
  chmod -R o+rX "$APP/client/dist" "$APP/client/public/icons"
}

database() {
  step "PostgreSQL и Redis"
  systemctl enable --now postgresql redis-server
  if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='anidale'" | grep -q 1; then
    DB_PASS=$(openssl rand -hex 24)
    sudo -u postgres psql -q -c "CREATE ROLE anidale LOGIN PASSWORD '$DB_PASS'"
    sudo -u postgres psql -q -c "CREATE DATABASE anidale OWNER anidale"
    echo "$DB_PASS" > /root/.anidale-db-pass && chmod 600 /root/.anidale-db-pass
  fi
}

env_file() {
  local f="$APP/server-go/.env"
  [ -f "$f" ] && return 0
  step "секреты (.env)"
  local db_pass; db_pass=$(cat /root/.anidale-db-pass)
  cat > "$f" <<EOF
APP_ENV=production
PORT=5000
LISTEN_HOST=127.0.0.1
TRUST_PROXY=1
CLIENT_URL=https://$DOMAIN
CLIENT_DIST=$APP/client/dist
STORAGE_DIR=$APP/storage
DB_LINK=postgresql://anidale:$db_pass@127.0.0.1:5432/anidale
REDIS_URL=redis://127.0.0.1:6379
JWT_ACCESS_SECRET=$(openssl rand -hex 48)
JWT_REFRESH_SECRET=$(openssl rand -hex 48)
PASS_PEPPER=$(openssl rand -hex 32)
MESSAGE_KEY=$(openssl rand -base64 32)
# Бакет S3 (Selectel): впишите ключи и перезапустите сервер (systemctl restart anidale). Пусто — файлы на диске
# S3_ENDPOINT=s3.ru-7.storage.selcloud.ru
# S3_REGION=ru-7
# S3_BUCKET=anidale-media
# S3_ACCESS_KEY=
# S3_SECRET_KEY=
# S3_PUBLIC_URL=$BUCKET_URL
EOF
  chown anidale:anidale "$f" && chmod 600 "$f"
  echo "!!! Сохраните MESSAGE_KEY из $f отдельно от сервера: без него переписки не прочитать."
}

services() {
  step "службы"
  for u in anidale anidale-media anidale-search anidale-render; do
    cp "$APP/deploy/$u.service" /etc/systemd/system/
  done
  # media читает из бакета только при настроенном S3 (тот же S3_PUBLIC_URL, что у сервера)
  local public_url=""
  public_url=$(grep -E '^S3_PUBLIC_URL=' "$APP/server-go/.env" 2>/dev/null | cut -d= -f2- | tr -d '"' || true)
  sed -i "s|STORAGE_PUBLIC_URL=.*|STORAGE_PUBLIC_URL=$public_url|" /etc/systemd/system/anidale-media.service
  sed -i "s|After=\(.*\)anidale-search.service|After=\1anidale-search.service anidale-render.service|" /etc/systemd/system/anidale.service
  systemctl daemon-reload
  systemctl enable anidale-media anidale-search anidale-render anidale
  systemctl restart anidale-media anidale-search anidale-render anidale
  # Ежедневная копия базы и файлов (03:17), хранится 14 дней
  install -d -o anidale -g anidale -m 700 /var/backups/anidale
  cp "$APP/deploy/anidale-backup.service" "$APP/deploy/anidale-backup.timer" /etc/systemd/system/
  systemctl daemon-reload
  systemctl enable --now anidale-backup.timer
  # Уведомления о сбоях и проверка каждые 10 минут; бот Telegram — в /etc/anidale/alert.env
  install -m 755 "$APP/deploy/anidale-alert.sh" /usr/local/bin/anidale-alert.sh
  install -m 755 "$APP/deploy/anidale-health.sh" /usr/local/bin/anidale-health.sh
  install -m 755 "$APP/deploy/anidale-alert-setup.sh" /usr/local/bin/anidale-alert-setup
  install -m 755 "$APP/deploy/anidale-keys-setup.sh" /usr/local/bin/anidale-keys-setup
  cp "$APP/deploy/anidale-alert@.service" "$APP/deploy/anidale-health.service" "$APP/deploy/anidale-health.timer" /etc/systemd/system/
  # 750 root:anidale: приложение читает отсюда fcm.json; alert.env сам по себе закрыт (600, root)
  install -d -m 750 -o root -g anidale /etc/anidale
  systemctl daemon-reload
  systemctl enable --now anidale-health.timer
}

web() {
  step "nginx"
  install -d /var/www/certbot
  local conf=/etc/nginx/nginx.conf
  # На сервере перед nginx стоит xray (VPN): nginx там слушает 127.0.0.1:8443 с PROXY protocol, а шаблон
  # рассчитан на 443. Перезапись сломала бы и сайт, и VPN — такой конфиг правится только вручную.
  if [ -f /usr/local/etc/xray/config.json ] && grep -q proxy_protocol "$conf" 2>/dev/null; then
    echo "!!! nginx: стоит xray, $conf не перезаписываю (шаблон — nginx/anidale.prod.conf)"
    return 0
  fi
  cp "$APP/nginx/anidale.prod.conf" "$conf"
  if [ ! -f "/etc/letsencrypt/live/$DOMAIN/fullchain.pem" ]; then
    # Сертификата ещё нет: временный самоподписанный, чтобы nginx поднялся; настоящий — шаг cert
    [ -f /etc/ssl/anidale-temp.crt ] || openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=$DOMAIN" \
      -keyout /etc/ssl/anidale-temp.key -out /etc/ssl/anidale-temp.crt 2>/dev/null
    sed -i "s|/etc/letsencrypt/live/$DOMAIN/fullchain.pem|/etc/ssl/anidale-temp.crt|; s|/etc/letsencrypt/live/$DOMAIN/privkey.pem|/etc/ssl/anidale-temp.key|" "$conf"
  fi
  nginx -t && systemctl enable nginx && systemctl reload-or-restart nginx
}

cert() {
  step "сертификат Let's Encrypt"
  certbot certonly --webroot -w /var/www/certbot -d "$DOMAIN" -d "www.$DOMAIN" \
    --agree-tos --register-unsafely-without-email --non-interactive \
    --deploy-hook "systemctl reload nginx"
  web
}

check() {
  step "проверка"
  sleep 10
  for u in anidale anidale-media anidale-search anidale-render nginx postgresql redis-server; do
    # is-active возвращает не 0 и для «ещё запускается» — это не ошибка скрипта
    printf '%-16s %s\n' "$u" "$(systemctl is-active "$u" || true)"
  done
  curl -fsS http://127.0.0.1:5000/healthz && echo
  echo "ГОТОВО"
}

case "${1:-all}" in
  all)    swap; packages; user_and_dirs; code; database; env_file; build; user_and_dirs; services; web; check ;;
  update) code; user_and_dirs; build; services; check ;;
  cert)   cert; check ;;
  *)      echo "использование: bootstrap.sh [all|update|cert]"; exit 1 ;;
esac
