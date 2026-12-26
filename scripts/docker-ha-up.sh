#!/usr/bin/env bash
# Kernpad Docker HA helper (plain Docker Compose, no Swarm).
#   up     : build image, start MySQL/Redis, start kernpad-a, kernpad-b, then Caddy
#   update : build image, rolling-recreate kernpad-b (a still serves), then
#            rolling-recreate kernpad-a (new b still serves) -> zero downtime
#   status : show services and container health
#   logs   : follow Kernpad + Caddy logs
# Environment: KERNPAD_VERSION, KERNPAD_MYSQL_PASSWORD,
#              KERNPAD_MYSQL_ROOT_PASSWORD, KERNPAD_REDIS_PASSWORD,
#              KERNPAD_MEILI_KEY, KERNPAD_STORAGE_ACCESS_KEY,
#              KERNPAD_STORAGE_SECRET_KEY, KERNPAD_HA_HTTP_PORT,
#              KERNPAD_BASE_URL. Optional: KERNPAD_STORAGE_ENDPOINT (browser
#              facing RustFS/S3 URL), KERNPAD_HA_DOMAIN (TLS hostname),
#              KERNPAD_HA_CADDYFILE (use
#              ./deploy/Caddyfile.ha-tls for HTTPS), KERNPAD_HA_CERT_DIR,
#              KERNPAD_HA_HTTPS_PORT, KERNPAD_HA_S3_*_PORT.
# Put them in .env next to docker-compose.ha.yml.
set -euo pipefail
cd "$(dirname "$0")/.."
# Keep the helper self-contained: values documented as ".env next to
# docker-compose.ha.yml" must be visible to both this script and Compose.
if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  . ./.env
  set +a
fi
COMPOSE=(docker compose -f docker-compose.ha.yml)

require_env() {
  local name="$1"
  [[ -n "${!name:-}" ]] || { echo "缺少环境变量 $name（请写入 .env 或 export）" >&2; exit 1; }
}

require_update_env() {
  require_env KERNPAD_MYSQL_PASSWORD
  require_env KERNPAD_MYSQL_ROOT_PASSWORD
  require_env KERNPAD_REDIS_PASSWORD
  require_env KERNPAD_MEILI_KEY
  require_env KERNPAD_STORAGE_ACCESS_KEY
  require_env KERNPAD_STORAGE_SECRET_KEY
}

service_id() {
  "${COMPOSE[@]}" ps -q "$1" | head -n 1
}

wait_healthy() {
  local svc="$1"
  local tries="${2:-60}"
  local id status
  for _ in $(seq 1 "$tries"); do
    id="$(service_id "$svc")"
    if [[ -n "$id" ]]; then
      status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id" 2>/dev/null || true)"
      if [[ "$status" == "healthy" ]]; then
        echo "$svc 已就绪（healthy）"
        return 0
      fi
      if [[ "$status" == "unhealthy" || "$status" == "exited" || "$status" == "dead" ]]; then
        echo "$svc 状态异常：$status" >&2
        "${COMPOSE[@]}" logs --tail=80 "$svc" >&2 || true
        return 1
      fi
    fi
    sleep 2
  done
  echo "等待 $svc 健康超时，请检查 docker compose logs" >&2
  "${COMPOSE[@]}" logs --tail=80 "$svc" >&2 || true
  return 1
}

rollout_service() {
  local svc="$1"
  echo "滚动更新 $svc ..."
  "${COMPOSE[@]}" up -d --no-deps --force-recreate "$svc"
  wait_healthy "$svc" 90
}

ensure_shared_services() {
  "${COMPOSE[@]}" up -d mysql redis meilisearch rustfs
  wait_healthy mysql 90
  wait_healthy redis 90
  wait_healthy meilisearch 60
  wait_healthy rustfs 60
  "${COMPOSE[@]}" run --rm --no-deps rustfs-init
}

case "${1:-up}" in
  up)
    require_update_env
    "${COMPOSE[@]}" build kernpad-a
    ensure_shared_services
    # 顺序启动两个副本，避免首次迁移并发竞争。
    "${COMPOSE[@]}" up -d --no-deps kernpad-a
    wait_healthy kernpad-a 90
    "${COMPOSE[@]}" up -d --no-deps kernpad-b
    wait_healthy kernpad-b 90
    "${COMPOSE[@]}" up -d --no-deps caddy
    wait_healthy caddy 30 || true
    "${COMPOSE[@]}" ps
    ;;
  update)
    require_update_env
    if [[ -z "$(service_id caddy)" ]]; then
      echo "HA 栈尚未启动，请先执行 $0 up" >&2
      exit 1
    fi
    "${COMPOSE[@]}" build kernpad-a
    ensure_shared_services
    # 先更新 b，a 保持在线；b 健康后再更新 a，始终至少一个副本可服务。
    rollout_service kernpad-b
    rollout_service kernpad-a
    "${COMPOSE[@]}" ps
    ;;
  status)
    "${COMPOSE[@]}" ps
    ;;
  logs)
    "${COMPOSE[@]}" logs -f --tail=200 kernpad-a kernpad-b caddy meilisearch rustfs
    ;;
  *)
    echo "用法: $0 {up|update|status|logs}" >&2
    exit 2
    ;;
esac
