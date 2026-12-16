#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
COMPOSE_PROJECT_NAME="tracey-test-$(openssl rand -hex 6)"
TRACEY_IMAGE="$COMPOSE_PROJECT_NAME:local"
APP_KEY="base64:$(openssl rand -base64 32)"
POSTGRES_PASSWORD="$(openssl rand -hex 24)"
TRACEY_BOOTSTRAP_TOKEN="$(openssl rand -hex 32)"
export COMPOSE_PROJECT_NAME TRACEY_IMAGE APP_KEY POSTGRES_PASSWORD TRACEY_BOOTSTRAP_TOKEN
export APP_URL=https://tracey.example.test SESSION_SECURE_COOKIE=true BIND_ADDRESS=127.0.0.1 PORT=0
export COMPOSE_DISABLE_ENV_FILE=1
cleanup() {
  docker compose down -v --remove-orphans
  docker image rm "$TRACEY_IMAGE" >/dev/null || true
}
trap cleanup EXIT
docker compose build server
docker compose up -d --no-build --wait --wait-timeout 150
base="http://$(docker compose port server 8000)"
for path in up register api/v1/health; do
  curl --fail --silent --show-error -H 'Host: tracey.example.test' "$base/$path" >/dev/null
done
docker compose exec -T server sh -ec 'test "$(id -u)" != 0 && test ! -e /app/.env && test -s /app/public/build/manifest.json'
for service in worker scheduler; do
  docker compose ps --services --status running | grep -qx "$service"
done
