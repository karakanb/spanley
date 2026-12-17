#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
COMPOSE_PROJECT_NAME="spanley-test-$(openssl rand -hex 6)"
SPANLEY_IMAGE="$COMPOSE_PROJECT_NAME:local"
APP_KEY="base64:$(openssl rand -base64 32)"
POSTGRES_PASSWORD="$(openssl rand -hex 24)"
SPANLEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
export COMPOSE_PROJECT_NAME SPANLEY_IMAGE APP_KEY POSTGRES_PASSWORD SPANLEY_BOOTSTRAP_TOKEN
unset SESSION_SECURE_COOKIE
export BIND_ADDRESS=127.0.0.1 PORT=0 APP_URL=http://localhost:8000
if [[ ${SPANLEY_BROWSER_TEST:-0} == 1 ]]; then
  PORT=18395
  APP_URL=http://localhost:$PORT
fi
export COMPOSE_DISABLE_ENV_FILE=1
cleanup() {
  docker compose down -v --remove-orphans
  docker image rm "$SPANLEY_IMAGE" >/dev/null || true
}
trap cleanup EXIT
docker compose build server
if ! docker compose up -d --no-build --wait --wait-timeout 150; then
  docker compose logs --tail=30 postgres migrate server
  exit 1
fi
base="http://$(docker compose port server 8000)"
for path in up register api/v1/health; do
  curl --fail --silent --show-error -H "Host: ${APP_URL#http://}" "$base/$path" >/dev/null
done
docker compose exec -T server sh -ec 'test "$(id -u)" != 0 && test ! -e /app/.env && test -s /app/public/build/manifest.json'
for service in worker scheduler; do
  docker compose ps --services --status running | grep -qx "$service"
done
if [[ ${SPANLEY_BROWSER_TEST:-0} == 1 ]]; then
  node scripts/browser/check.mjs
fi
