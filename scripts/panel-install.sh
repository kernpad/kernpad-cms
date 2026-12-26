#!/usr/bin/env bash
# Kernpad 宝塔 / 1Panel 面板可点击脚本
# 用法：把本脚本完整粘贴到面板的「计划任务 / 脚本库」，修改下面配置后保存，点击「执行」。
# 执行前请把 Kernpad 的 install.sh 和 Linux 二进制 kernpad-linux-amd64 上传到 INSTALL_DIR。
set -Eeuo pipefail

# ====================== 可修改配置 ======================
# 操作：install（安装/自动升级）| upgrade | status | backups | rollback | logs | doctor | list | backup | verify-backup | plan | self-update | version | cert | uninstall
ACTION="install"
# 上传 install.sh 与 kernpad-linux-amd64 的目录
INSTALL_DIR="/opt/kernpad-install"
# 待安装/升级的 Linux 二进制（留空 = $INSTALL_DIR/kernpad-linux-amd64）
BINARY=""
# Kernpad 应用目录（与 install.sh 默认一致）
APP_DIR="/opt/kernpad"
# systemd 服务名（留空 = /opt/kernpad 使用 kernpad，其他 APP_DIR 自动派生独立服务名）
SERVICE=""
# 全新安装时的监听端口、站点地址
PORT="8080"
BASE_URL=""
# 全新安装时的数据库：sqlite | mysql | postgres（已有安装升级会保留原配置）
DRIVER="sqlite"
DB_HOST="127.0.0.1"
DB_PORT=""
DB_NAME="kernpad"
DB_USER="kernpad"
DB_PASS=""
# 待安装/升级二进制的 SHA-256（可选；目录下存在 <BINARY>.sha256 时 install.sh 会自动校验）
SHA256=""
# 保留最近多少个升级备份（0 = 不清理）
KEEP_BACKUPS="10"
# 是否自动回滚失败的升级（1=是，0=否）
AUTO_ROLLBACK="1"
# 是否允许降级到旧版本（1=允许，默认 0 禁止）
ALLOW_DOWNGRADE="0"
# 反向代理：域名留空则不生成站点配置；例如 blog.example.com
PROXY_DOMAIN=""
PROXY_TYPE="nginx"
# 自动把生成的 Nginx 配置复制到 /etc/nginx/conf.d 并重载（1=是）
APPLY_PROXY="0"
# 宝塔 / 1Panel 自动建站：留空不启用；可选 bt 或 1panel
PANEL=""
# 面板站点域名（留空沿用 PROXY_DOMAIN）
PANEL_DOMAIN=""
# 面板 Nginx 站点配置目录（留空自动探测）
PANEL_CONF_DIR=""
# 面板重载 Nginx 的自定义命令（留空自动探测）
PANEL_RELOAD_CMD=""
# 自动申请 HTTPS 证书的域名（留空不启用；需先正确解析到本机并开放 80 端口）
ACME_DOMAIN=""
ACME_EMAIL=""
ACME_WEBROOT="/var/www/html"
# 使用 Let's Encrypt 测试环境（1=是，调试用）
ACME_STAGING="0"
# 升级时使用 SO_REUSEPORT 零停机切换（默认开启；0=允许短暂重启）
ZERO_DOWNTIME="${KERNPAD_ZERO_DOWNTIME:-1}"
# 卸载前是否创建最终备份（1=是）
UNINSTALL_BACKUP="1"
# 定时备份：hourly | daily | 03:30（留空不启用）
BACKUP_SCHEDULE=""
# 备份后 rsync/scp 同步目标，例如 user@host:/backup/kernpad（可选）
BACKUP_REMOTE=""
# 卸载时是否同时删除全部数据（0=保留数据，1=彻底删除，不可恢复！）
PURGE_DATA="0"
# ========================================================

# 环境变量覆盖（可选，供命令行/测试调用；下面直接修改顶部配置即可）
ACTION="${KERNPAD_ACTION:-$ACTION}"
INSTALL_DIR="${KERNPAD_INSTALL_DIR:-$INSTALL_DIR}"
APP_DIR="${KERNPAD_APP_DIR:-$APP_DIR}"
SERVICE="${KERNPAD_SERVICE:-$SERVICE}"
PORT="${KERNPAD_PORT:-$PORT}"
BASE_URL="${KERNPAD_BASE_URL:-$BASE_URL}"
DRIVER="${KERNPAD_DRIVER:-$DRIVER}"
DB_HOST="${KERNPAD_DB_HOST:-$DB_HOST}"
DB_PORT="${KERNPAD_DB_PORT:-$DB_PORT}"
DB_NAME="${KERNPAD_DB_NAME:-$DB_NAME}"
DB_USER="${KERNPAD_DB_USER:-$DB_USER}"
DB_PASS="${KERNPAD_DB_PASS:-$DB_PASS}"
SHA256="${KERNPAD_SHA256:-$SHA256}"
KEEP_BACKUPS="${KERNPAD_KEEP_BACKUPS:-$KEEP_BACKUPS}"
PURGE_DATA="${KERNPAD_PURGE_DATA:-$PURGE_DATA}"
AUTO_ROLLBACK="${KERNPAD_AUTO_ROLLBACK:-$AUTO_ROLLBACK}"
ALLOW_DOWNGRADE="${KERNPAD_ALLOW_DOWNGRADE:-$ALLOW_DOWNGRADE}"
PROXY_DOMAIN="${KERNPAD_PROXY_DOMAIN:-$PROXY_DOMAIN}"
PROXY_TYPE="${KERNPAD_PROXY_TYPE:-$PROXY_TYPE}"
APPLY_PROXY="${KERNPAD_APPLY_PROXY:-$APPLY_PROXY}"
UNINSTALL_BACKUP="${KERNPAD_UNINSTALL_BACKUP:-$UNINSTALL_BACKUP}"
BACKUP_SCHEDULE="${KERNPAD_BACKUP_SCHEDULE:-$BACKUP_SCHEDULE}"
BACKUP_REMOTE="${KERNPAD_BACKUP_REMOTE:-$BACKUP_REMOTE}"
PANEL="${KERNPAD_PANEL:-$PANEL}"
PANEL_DOMAIN="${KERNPAD_PANEL_DOMAIN:-$PANEL_DOMAIN}"
PANEL_CONF_DIR="${KERNPAD_PANEL_CONF_DIR:-$PANEL_CONF_DIR}"
PANEL_RELOAD_CMD="${KERNPAD_PANEL_RELOAD_CMD:-$PANEL_RELOAD_CMD}"
ACME_DOMAIN="${KERNPAD_ACME_DOMAIN:-$ACME_DOMAIN}"
ACME_EMAIL="${KERNPAD_ACME_EMAIL:-$ACME_EMAIL}"
ACME_WEBROOT="${KERNPAD_ACME_WEBROOT:-$ACME_WEBROOT}"
ACME_STAGING="${KERNPAD_ACME_STAGING:-$ACME_STAGING}"
ZERO_DOWNTIME="${KERNPAD_ZERO_DOWNTIME:-$ZERO_DOWNTIME}"
BINARY="${KERNPAD_BINARY:-${BINARY:-$INSTALL_DIR/kernpad-linux-amd64}}"
# 命令行操作优先（例如 bash panel-install.sh status）
[[ -n "${1:-}" ]] && ACTION="$1"

SCRIPT="$INSTALL_DIR/install.sh"
if [[ ! -f "$SCRIPT" ]]; then
  echo "找不到安装脚本：$SCRIPT" >&2
  echo "请先把 install.sh 上传到 $INSTALL_DIR（本配置中的 INSTALL_DIR）" >&2
  exit 1
fi

require_binary() {
  if [[ ! -f "$BINARY" ]]; then
    echo "找不到 Kernpad Linux 二进制：$BINARY" >&2
    echo "请先把 kernpad-linux-amd64 上传到 $INSTALL_DIR（或只执行 status/backups/logs/rollback/uninstall）" >&2
    exit 1
  fi
  chmod +x "$BINARY" 2>/dev/null || true
}

case "$ACTION" in
  install)
    require_binary
    svc_args=()
    [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    [[ -n "$SHA256" ]] && svc_args+=(--sha256 "$SHA256")
    [[ -n "$KEEP_BACKUPS" ]] && svc_args+=(--keep-backups "$KEEP_BACKUPS")
    [[ "$AUTO_ROLLBACK" == "0" ]] && svc_args+=(--no-auto-rollback)
    [[ "$ALLOW_DOWNGRADE" == "1" ]] && svc_args+=(--allow-downgrade)
    [[ -n "$PROXY_DOMAIN" ]] && svc_args+=(--proxy-domain "$PROXY_DOMAIN" --proxy-type "$PROXY_TYPE")
    [[ "$APPLY_PROXY" == "1" ]] && svc_args+=(--apply-proxy)
    [[ -n "$BACKUP_SCHEDULE" ]] && svc_args+=(--backup-schedule "$BACKUP_SCHEDULE")
    [[ -n "$BACKUP_REMOTE" ]] && svc_args+=(--backup-remote "$BACKUP_REMOTE")
    [[ -n "$PANEL" ]] && svc_args+=(--panel "$PANEL")
    [[ -n "$PANEL_DOMAIN" ]] && svc_args+=(--panel-domain "$PANEL_DOMAIN")
    [[ -n "$PANEL_CONF_DIR" ]] && svc_args+=(--panel-conf-dir "$PANEL_CONF_DIR")
    [[ -n "$ACME_DOMAIN" ]] && svc_args+=(--acme-domain "$ACME_DOMAIN")
    [[ -n "$ACME_EMAIL" ]] && svc_args+=(--acme-email "$ACME_EMAIL")
    [[ -n "$ACME_WEBROOT" ]] && svc_args+=(--acme-webroot "$ACME_WEBROOT")
    [[ "$ACME_STAGING" == "1" ]] && svc_args+=(--acme-staging)
    [[ "$ZERO_DOWNTIME" == "1" ]] && svc_args+=(--zero-downtime)
    export KERNPAD_PANEL_RELOAD_CMD="$PANEL_RELOAD_CMD"
    if [[ -f "$APP_DIR/kernpad.toml" || -f "$APP_DIR/bin/kernpad" || -f "$APP_DIR/kernpad" ]]; then
      # 已安装：让 install.sh 自行检测升级并保留配置，不传端口/地址/数据库参数，
      # 否则会用默认值覆盖健康检查端口或误要求填写数据库密码。
      exec bash "$SCRIPT" install --yes --binary "$BINARY" --app-dir "$APP_DIR" "${svc_args[@]}"
    fi
    args=(install --yes --binary "$BINARY" --app-dir "$APP_DIR" --port "$PORT" "${svc_args[@]}")
    [[ -n "$BASE_URL" ]] && args+=(--base-url "$BASE_URL")
    driver="${DRIVER,,}"
    case "$driver" in
      sqlite)
        ;;
      mysql|mariadb)
        [[ -n "$DB_PASS" ]] || { echo "使用 MySQL 时请在脚本顶部填写 DB_PASS" >&2; exit 1; }
        args+=(--driver mysql --db-host "$DB_HOST" --db-name "$DB_NAME" --db-user "$DB_USER")
        export KERNPAD_DB_PASS="$DB_PASS"
        [[ -n "$DB_PORT" ]] && args+=(--db-port "$DB_PORT")
        ;;
      postgres|postgresql|pg)
        [[ -n "$DB_PASS" ]] || { echo "使用 PostgreSQL 时请在脚本顶部填写 DB_PASS" >&2; exit 1; }
        args+=(--driver postgres --db-host "$DB_HOST" --db-name "$DB_NAME" --db-user "$DB_USER")
        export KERNPAD_DB_PASS="$DB_PASS"
        [[ -n "$DB_PORT" ]] && args+=(--db-port "$DB_PORT")
        ;;
      *)
        echo "不支持的 DRIVER：$DRIVER（可选 sqlite / mysql / postgres）" >&2
        exit 1
        ;;
    esac
    exec bash "$SCRIPT" "${args[@]}"
    ;;
  upgrade)
    require_binary
    svc_args=()
    [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    [[ -n "$SHA256" ]] && svc_args+=(--sha256 "$SHA256")
    [[ -n "$KEEP_BACKUPS" ]] && svc_args+=(--keep-backups "$KEEP_BACKUPS")
    [[ "$AUTO_ROLLBACK" == "0" ]] && svc_args+=(--no-auto-rollback)
    [[ "$ALLOW_DOWNGRADE" == "1" ]] && svc_args+=(--allow-downgrade)
    [[ -n "$PROXY_DOMAIN" ]] && svc_args+=(--proxy-domain "$PROXY_DOMAIN" --proxy-type "$PROXY_TYPE")
    [[ "$APPLY_PROXY" == "1" ]] && svc_args+=(--apply-proxy)
    [[ -n "$BACKUP_SCHEDULE" ]] && svc_args+=(--backup-schedule "$BACKUP_SCHEDULE")
    [[ -n "$BACKUP_REMOTE" ]] && svc_args+=(--backup-remote "$BACKUP_REMOTE")
    [[ -n "$PANEL" ]] && svc_args+=(--panel "$PANEL")
    [[ -n "$PANEL_DOMAIN" ]] && svc_args+=(--panel-domain "$PANEL_DOMAIN")
    [[ -n "$PANEL_CONF_DIR" ]] && svc_args+=(--panel-conf-dir "$PANEL_CONF_DIR")
    [[ -n "$ACME_DOMAIN" ]] && svc_args+=(--acme-domain "$ACME_DOMAIN")
    [[ -n "$ACME_EMAIL" ]] && svc_args+=(--acme-email "$ACME_EMAIL")
    [[ -n "$ACME_WEBROOT" ]] && svc_args+=(--acme-webroot "$ACME_WEBROOT")
    [[ "$ACME_STAGING" == "1" ]] && svc_args+=(--acme-staging)
    [[ "$ZERO_DOWNTIME" == "1" ]] && svc_args+=(--zero-downtime)
    export KERNPAD_PANEL_RELOAD_CMD="$PANEL_RELOAD_CMD"
    exec bash "$SCRIPT" upgrade --yes --binary "$BINARY" --app-dir "$APP_DIR" "${svc_args[@]}"
  ;;
  status)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" status --app-dir "$APP_DIR" "${svc_args[@]}"
  ;;
  doctor)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" doctor --app-dir "$APP_DIR" "${svc_args[@]}"
  ;;
  list)
    exec bash "$SCRIPT" list
  ;;
  backup)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" backup --yes --app-dir "$APP_DIR" "${svc_args[@]}" --keep-backups "$KEEP_BACKUPS"
  ;;
  verify-backup)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    args=(verify-backup --app-dir "$APP_DIR" "${svc_args[@]}")
    [[ -n "${2:-}" ]] && args+=("${2:-}")
    exec bash "$SCRIPT" "${args[@]}"
  ;;
  self-update)
    [[ -n "${2:-}" ]] || { echo "用法: $0 self-update <新版 install.sh 路径或 URL>" >&2; exit 1; }
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" self-update --app-dir "$APP_DIR" "${svc_args[@]}" "$2"
  ;;
  version)
    exec bash "$SCRIPT" version
  ;;
  cert)
    svc_args=()
    [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    [[ -n "$PANEL" ]] && svc_args+=(--panel "$PANEL")
    [[ -n "$PANEL_DOMAIN" ]] && svc_args+=(--panel-domain "$PANEL_DOMAIN")
    [[ -n "$PANEL_CONF_DIR" ]] && svc_args+=(--panel-conf-dir "$PANEL_CONF_DIR")
    [[ -n "$PROXY_DOMAIN" ]] && svc_args+=(--proxy-domain "$PROXY_DOMAIN" --proxy-type "$PROXY_TYPE")
    [[ "$APPLY_PROXY" == "1" ]] && svc_args+=(--apply-proxy)
    [[ -n "$ACME_DOMAIN" ]] && svc_args+=(--acme-domain "$ACME_DOMAIN")
    [[ -n "$ACME_EMAIL" ]] && svc_args+=(--acme-email "$ACME_EMAIL")
    [[ -n "$ACME_WEBROOT" ]] && svc_args+=(--acme-webroot "$ACME_WEBROOT")
    [[ "$ACME_STAGING" == "1" ]] && svc_args+=(--acme-staging)
    export KERNPAD_PANEL_RELOAD_CMD="$PANEL_RELOAD_CMD"
    exec bash "$SCRIPT" cert --yes --app-dir "$APP_DIR" "${svc_args[@]}"
  ;;
  plan)
    require_binary
    svc_args=()
    [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    [[ -n "$SHA256" ]] && svc_args+=(--sha256 "$SHA256")
    [[ -n "$KEEP_BACKUPS" ]] && svc_args+=(--keep-backups "$KEEP_BACKUPS")
    [[ "$AUTO_ROLLBACK" == "0" ]] && svc_args+=(--no-auto-rollback)
    [[ "$ALLOW_DOWNGRADE" == "1" ]] && svc_args+=(--allow-downgrade)
    [[ -n "$PROXY_DOMAIN" ]] && svc_args+=(--proxy-domain "$PROXY_DOMAIN" --proxy-type "$PROXY_TYPE")
    [[ "$APPLY_PROXY" == "1" ]] && svc_args+=(--apply-proxy)
    [[ -n "$BACKUP_SCHEDULE" ]] && svc_args+=(--backup-schedule "$BACKUP_SCHEDULE")
    [[ -n "$BACKUP_REMOTE" ]] && svc_args+=(--backup-remote "$BACKUP_REMOTE")
    [[ -n "$PANEL" ]] && svc_args+=(--panel "$PANEL")
    [[ -n "$PANEL_DOMAIN" ]] && svc_args+=(--panel-domain "$PANEL_DOMAIN")
    [[ -n "$PANEL_CONF_DIR" ]] && svc_args+=(--panel-conf-dir "$PANEL_CONF_DIR")
    [[ -n "$ACME_DOMAIN" ]] && svc_args+=(--acme-domain "$ACME_DOMAIN")
    [[ -n "$ACME_EMAIL" ]] && svc_args+=(--acme-email "$ACME_EMAIL")
    [[ -n "$ACME_WEBROOT" ]] && svc_args+=(--acme-webroot "$ACME_WEBROOT")
    [[ "$ACME_STAGING" == "1" ]] && svc_args+=(--acme-staging)
    [[ "$ZERO_DOWNTIME" == "1" ]] && svc_args+=(--zero-downtime)
    export KERNPAD_PANEL_RELOAD_CMD="$PANEL_RELOAD_CMD"
    if [[ -f "$APP_DIR/kernpad.toml" || -f "$APP_DIR/bin/kernpad" || -f "$APP_DIR/kernpad" ]]; then
      exec bash "$SCRIPT" plan --binary "$BINARY" --app-dir "$APP_DIR" "${svc_args[@]}"
    fi
    args=(plan --binary "$BINARY" --app-dir "$APP_DIR" --port "$PORT" "${svc_args[@]}")
    [[ -n "$BASE_URL" ]] && args+=(--base-url "$BASE_URL")
    driver="${DRIVER,,}"
    case "$driver" in
      sqlite)
        ;;
      mysql|mariadb)
        args+=(--driver mysql --db-host "$DB_HOST" --db-name "$DB_NAME" --db-user "$DB_USER")
        [[ -n "$DB_PASS" ]] && export KERNPAD_DB_PASS="$DB_PASS"
        [[ -n "$DB_PORT" ]] && args+=(--db-port "$DB_PORT")
        ;;
      postgres|postgresql|pg)
        args+=(--driver postgres --db-host "$DB_HOST" --db-name "$DB_NAME" --db-user "$DB_USER")
        [[ -n "$DB_PASS" ]] && export KERNPAD_DB_PASS="$DB_PASS"
        [[ -n "$DB_PORT" ]] && args+=(--db-port "$DB_PORT")
        ;;
      *)
        echo "不支持的 DRIVER：$DRIVER（可选 sqlite / mysql / postgres）" >&2
        exit 1
        ;;
    esac
    exec bash "$SCRIPT" "${args[@]}"
    ;;
  backups)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" backups --app-dir "$APP_DIR" "${svc_args[@]}"
  ;;
  rollback)
    backup="${2:-}"
    args=(rollback --yes --app-dir "$APP_DIR")
    [[ -n "$SERVICE" ]] && args+=(--service "$SERVICE")
    [[ -n "$backup" ]] && args+=("$backup")
    exec bash "$SCRIPT" "${args[@]}"
  ;;
  logs)
    svc_args=(); [[ -n "$SERVICE" ]] && svc_args+=(--service "$SERVICE")
    exec bash "$SCRIPT" logs --app-dir "$APP_DIR" "${svc_args[@]}" "${2:-100}"
  ;;
  uninstall)
    args=(uninstall --yes --app-dir "$APP_DIR")
    [[ -n "$SERVICE" ]] && args+=(--service "$SERVICE")
    [[ "$PURGE_DATA" == "1" ]] && args+=(--purge-data)
    [[ "$UNINSTALL_BACKUP" == "0" ]] && args+=(--no-uninstall-backup)
    exec bash "$SCRIPT" "${args[@]}"
    ;;
  *)
    echo "未知操作：$ACTION" >&2
    echo "可选：install | upgrade | status | backups | rollback | logs | doctor | list | backup | verify-backup | plan | self-update | version | cert | uninstall" >&2
    exit 1
    ;;
esac
