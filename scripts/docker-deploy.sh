#!/usr/bin/env bash
# Kernpad Docker Compose 一键部署
# 用法：bash scripts/docker-deploy.sh [--no-build] [--arm64] [--image IMAGE] [--version VERSION]
set -Eeuo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

VERSION="${KERNPAD_VERSION:-1.0.0}"
IMAGE=""
PLATFORM=""
NO_BUILD=0
PROFILES=()
FULL=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --no-build) NO_BUILD=1; shift ;;
    --arm64) PLATFORM="linux/arm64"; shift ;;
    --full) FULL=1; shift ;;
    --with-cache) PROFILES+=(--profile cache); shift ;;
    --with-search) PROFILES+=(--profile search); shift ;;
    --with-mysql) PROFILES+=(--profile mysql); shift ;;
    --image) IMAGE="${2:?--image 需要参数}"; shift 2 ;;
    --version) VERSION="${2:?--version 需要参数}"; shift 2 ;;
    -h|--help) echo "用法：bash scripts/docker-deploy.sh [--no-build] [--arm64] [--full] [--with-cache|--with-search|--with-mysql] [--image IMAGE] [--version VERSION]"; exit 0 ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

if [[ "$FULL" -eq 1 ]]; then
  PROFILES+=(--profile cache --profile search)
  export KERNPAD_REDIS_ADDR="${KERNPAD_REDIS_ADDR:-redis:6379}"
  export KERNPAD_MEILI_HOST="${KERNPAD_MEILI_HOST:-http://meilisearch:7700}"
  export KERNPAD_MEILI_KEY="${KERNPAD_MEILI_KEY:-kernpad-meili-change-me}"
fi

if ! command -v docker >/dev/null 2>&1; then
  echo "错误：未找到 docker。请先安装 Docker Engine 或 Docker Desktop。" >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  echo "错误：Docker 服务未运行或当前用户无权限访问 Docker daemon。" >&2
  exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
  echo "错误：未找到 docker compose 插件（需要 Docker Compose v2）。" >&2
  exit 1
fi

if [[ -n "$PLATFORM" ]]; then
  export DOCKER_DEFAULT_PLATFORM="$PLATFORM"
  echo "==> 使用平台：$PLATFORM（在非原生 CPU 上需要 QEMU / buildx 支持）"
fi
if [[ -n "$IMAGE" ]]; then
  echo "==> 使用镜像：$IMAGE"
  export KERNPAD_IMAGE="$IMAGE"
fi

if [[ "$NO_BUILD" -eq 1 ]]; then
  echo "==> 启动已有镜像（跳过构建）…"
  docker compose "${PROFILES[@]}" up -d --no-build
elif [[ -n "$IMAGE" ]]; then
  echo "==> 构建并启动 $IMAGE …"
  if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
    echo "错误：镜像 $IMAGE 不存在，请先 docker build/pull，或去掉 --no-build 与 --image 后重试。" >&2
    exit 1
  fi
  KERNPAD_IMAGE="$IMAGE" docker compose "${PROFILES[@]}" up -d --no-build
else
  echo "==> 构建并启动 Kernpad ${VERSION} …"
  KERNPAD_VERSION="$VERSION" docker compose "${PROFILES[@]}" up -d --build
fi

echo "==> 等待健康检查…"
PORT="${KERNPAD_PORT:-8080}"
for i in $(seq 1 45); do
  if command -v curl >/dev/null 2>&1 && curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    echo "Kernpad 已就绪：http://127.0.0.1:${PORT}/"
    echo "容器状态："
    docker compose ps
    exit 0
  fi
  sleep 2
done
echo "警告：健康检查未在 90 秒内通过，最近日志：" >&2
docker compose logs --tail=40 kernpad >&2 || true
exit 1
