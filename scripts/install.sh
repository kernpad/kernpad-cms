#!/usr/bin/env bash
# Kernpad 服务器端一键安装 / 升级 / 备份回滚脚本（installer 1.0.0）
# 适用于 Linux + systemd（Ubuntu/Debian/CentOS/Rocky/Alma 等，amd64/arm64）
# 用法：bash install.sh [menu|install|upgrade|status|backups|rollback|logs|uninstall|web|cert|doctor|plan] [选项]
set -Eeuo pipefail

# ------------------------- 默认配置 -------------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SERVICE_ENV="${KERNPAD_SERVICE:-}"
SERVICE="${SERVICE_ENV:-kernpad}"
SERVICE_EXPLICIT=0
[[ -n "$SERVICE_ENV" ]] && SERVICE_EXPLICIT=1
SERVICE_USER="kernpad"
if [[ -n "${KERNPAD_SERVICE_USER:-}" ]]; then SERVICE_USER="$KERNPAD_SERVICE_USER"; fi
APP_DIR="${KERNPAD_APP_DIR:-/opt/kernpad}"
DATA_DIR=""
PORT=""
BASE_URL=""
BIN=""
CONFIG=""
UNIT=""
WEB_PORT="${KERNPAD_WEB_PORT:-8090}"
AUDIT_LOG="${KERNPAD_INSTALL_LOG:-/var/log/kernpad-install.log}"
KEEP_BACKUPS="${KERNPAD_KEEP_BACKUPS:-10}"
EXPECTED_SHA256="${KERNPAD_SHA256:-}"
DB_PASS_FILE=""
AUTO_ROLLBACK=1
LOCK_FILE=""
_FLOCK_HELD=0
INSTALLER_VERSION="1.0.0"
PLAN_ONLY=0
ALLOW_DOWNGRADE=0
JSON_OUTPUT=0
OFFLINE=0
PROXY_DOMAIN=""
PROXY_TYPE="nginx"
SSL_CERT=""
SSL_KEY=""
APPLY_PROXY=0
BACKUP_REMOTE=""
BACKUP_SCHEDULE=""
BUNDLE=""
SIG_FILE=""
PUBKEY_FILE=""
REMOVE_USER=0
PURGE_ALL=0
UNINSTALL_BACKUP=1
LOG_LINES=""
LOG_SINCE=""
ACME_DOMAIN="${KERNPAD_ACME_DOMAIN:-}"
ACME_EMAIL="${KERNPAD_ACME_EMAIL:-}"
ACME_WEBROOT="${KERNPAD_ACME_WEBROOT:-/var/www/html}"
ACME_STAGING=0
PANEL="${KERNPAD_PANEL:-}"
PANEL_DOMAIN=""
PANEL_CONF_DIR="${KERNPAD_PANEL_CONF_DIR:-}"
PANEL_RELOAD_CMD="${KERNPAD_PANEL_RELOAD_CMD:-}"
ZERO_DOWNTIME=1
CONFIG_FILE=""
DB_BACKUP_OK=0
PROXY_FILE=""
PROXY_APPLIED=0

ACTION=""
ARG1=""
HAS_OPTS=0
ASSUME_YES=0
INTERACTIVE=0

BINARY_SRC=""
DRIVER=""
DRIVER_SET=0
DSN=""
DB_HOST=""
DB_PORT=""
DB_NAME=""
DB_USER=""
DB_PASS=""
DB_DSN=""
SKIP_DATA_BACKUP=0
PURGE_DATA=0

SRC_BIN=""
NEW_VERSION=""
OLD_VERSION=""
BACKUP_DIR=""
TMP_DIR=""
SERVICE_WAS_STOPPED=0

# ------------------------- 输出工具 -------------------------
if [[ -t 1 ]]; then
  C_INFO=$'\033[36m'; C_OK=$'\033[32m'; C_WARN=$'\033[33m'; C_ERR=$'\033[31m'; C_END=$'\033[0m'
else
  C_INFO=""; C_OK=""; C_WARN=""; C_ERR=""; C_END=""
fi
say()  { printf '%s==>%s %s\n' "$C_INFO" "$C_END" "$*"; }
ok()   { printf '%s  OK%s %s\n' "$C_OK" "$C_END" "$*"; }
warn() { printf '%s警告:%s %s\n' "$C_WARN" "$C_END" "$*" >&2; }
die()  { printf '%s错误:%s %s\n' "$C_ERR" "$C_END" "$*" >&2; exit "${DIE_CODE:-1}"; }

json_escape() {
  local s="$1"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  s="${s//$'\n'/\\n}"
  s="${s//$'\r'/}"
  s="${s//$'\t'/\\t}"
  printf '%s' "$s"
}

cleanup() {
  if [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]]; then
    rm -rf -- "$TMP_DIR"
  fi
  # 清理上次中断可能遗留的临时文件（只清当前实例自己的文件）
  rm -f "/etc/systemd/system/.${SERVICE}.service.tmp" 2>/dev/null || true
  rm -f "${BIN}.new."* 2>/dev/null || true
  rm -f "${BIN}.rollback."* 2>/dev/null || true
  if [[ "$_FLOCK_HELD" -eq 1 && -n "$LOCK_FILE" ]]; then
    rm -f "$LOCK_FILE" 2>/dev/null || true
  fi
}
trap cleanup EXIT

audit() {
  local msg="$1"
  [[ -n "$AUDIT_LOG" ]] || return 0
  local dir
  dir="$(dirname "$AUDIT_LOG")"
  [[ -d "$dir" ]] || mkdir -p "$dir" 2>/dev/null || return 0
  touch "$AUDIT_LOG" 2>/dev/null || return 0
  chmod 600 "$AUDIT_LOG" 2>/dev/null || true
  printf '%s action=%s service=%s app=%s version=%s %s\n' \
    "$(date -Is)" "${ACTION:-menu}" "${SERVICE:-kernpad}" "${APP_DIR:-}" "${NEW_VERSION:-$(current_version "$BIN" 2>/dev/null || true)}" "$msg" >> "$AUDIT_LOG" 2>/dev/null || true
}

acquire_lock() {
  require_cmd flock
  mkdir -p /run/lock 2>/dev/null || true
  LOCK_FILE="/run/lock/kernpad-install-${SERVICE}.lock"
  exec 9>"$LOCK_FILE"
  if ! flock -n 9; then
    DIE_CODE=4 die "已有安装/升级/回滚任务正在运行（锁：$LOCK_FILE）。请等待其结束后重试。"
  fi
  _FLOCK_HELD=1
}

on_error() {
  local ec=$?
  audit "result=failed exit=$ec"
  if [[ "$SERVICE_WAS_STOPPED" -eq 1 ]]; then
    warn "安装/升级过程中断（退出码 $ec），尝试重新启动原服务…"
    systemctl start "$SERVICE" >/dev/null 2>&1 || true
  fi
  exit "$ec"
}
trap on_error ERR

usage() {
  cat <<'EOF'
Kernpad 服务器端一键安装 / 升级脚本（Linux + systemd）

用法：
  bash install.sh                    中文交互菜单
  bash install.sh menu [选项]        中文交互菜单（可配合 --app-dir /tmp/demo 做隔离演示）
  bash install.sh install [选项]     全新安装或升级（幂等）
  bash install.sh upgrade [选项]     升级到新版本（升级前自动备份）
  bash install.sh status             查看服务状态、版本与健康检查
  bash install.sh backups            列出安装脚本创建的备份
  bash install.sh rollback [备份ID]  回滚到上一版本（默认最新备份）
  bash install.sh logs [行数]        查看服务日志（默认最近 100 行）
  bash install.sh uninstall [--purge-data]  卸载服务（默认保留数据）
  bash install.sh web [--web-port PORT]     启动浏览器图形安装/管理界面（默认 0.0.0.0:8090）
  bash install.sh doctor [--json]     体检：服务、健康检查、端口、数据库、磁盘、证书等
  bash install.sh plan [选项]         预演安装/升级，不修改系统（等同 --dry-run）
  bash install.sh list [--json]       列出本机检测到的 Kernpad 实例
  bash install.sh backup [选项]       只创建一次备份（可配合定时任务/异机同步）
  bash install.sh verify-backup [备份ID]  校验备份的 SHA256 清单与归档完整性
  bash install.sh self-update [文件|URL]  更新安装脚本自身（先备份旧脚本并 bash -n 校验）
  bash install.sh cert [选项]         申请/续期 Let's Encrypt 证书（自动检测 certbot 或 acme.sh）
  bash install.sh version             查看安装脚本版本

常用选项：
  --binary PATH|URL       Kernpad Linux 二进制文件路径或下载地址
  --port PORT             监听端口，默认 8080（仅新安装或缺少 service 时生效）
  --app-dir DIR           应用目录，默认 /opt/kernpad
  --service NAME          systemd 服务名，默认 kernpad；使用非默认 --app-dir 时
                          自动派生独立服务名（如 kernpad-demo），避免影响已有安装
  --data-dir DIR          数据目录，默认 <app-dir>/data
  --base-url URL          站点访问地址，如 https://blog.example.com
  --driver sqlite|mysql|postgres
                          数据库类型，默认 sqlite（仅全新安装时配置）
  --dsn DSN               外部数据库连接串（priority 高于 --db-*）
  --db-host HOST          数据库主机，默认 127.0.0.1
  --db-port PORT          数据库端口，MySQL 默认 3306，PostgreSQL 默认 5432
  --db-name NAME          数据库名，默认 kernpad
  --db-user USER          数据库用户，默认 kernpad
  --db-pass PASS          数据库密码（会出现在进程参数中，推荐改用 --db-pass-file 或 KERNPAD_DB_PASS）
  --db-pass-file FILE     从文件读取数据库密码（取第一行）
  --sha256 HASH           校验待安装二进制的 SHA-256；本地存在 <binary>.sha256 时也会自动校验
  --keep-backups N        只保留最近 N 个升级备份，默认 10（设为 0 不清理）
  --no-auto-rollback      升级后健康检查失败时不自动回滚（默认会自动回滚）
  --no-data-backup        升级时只备份程序/配置，不备份数据目录
  --purge-data            卸载时同时删除全部数据（不可恢复）
  --web-port PORT         网页图形安装界面的监听端口，默认 8090（仅 web 使用）
  --dry-run, --plan       预演：打印将执行的动作，不修改系统/不停止服务
  --json                  以 JSON 输出 status / doctor / list / backups
  --config FILE           从文件加载配置（KEY=VALUE，命令行参数优先）
  --allow-downgrade       允许升级到比当前更旧的版本（默认禁止）
  --offline               离线模式：禁止下载 URL，只使用本地文件
  --bundle FILE.tar.gz    离线包（解压后自动查找 kernpad 与安装脚本）
  --sig FILE              二进制或脚本的签名文件（配合 minisign/cosign）
  --pubkey FILE           验签公钥（minisign/cosign 公钥文件）
  --proxy-domain DOMAIN   生成 Nginx/Caddy 反向代理配置片段（站点域名）
  --proxy-type nginx|caddy  反向代理类型，默认 nginx
  --ssl-cert FILE / --ssl-key FILE  在 Nginx 配置中启用 HTTPS 证书
  --apply-proxy           尝试将生成的 Nginx 配置安装到 /etc/nginx/conf.d 并重载
  --acme-domain DOMAIN    自动申请 HTTPS 证书的域名（兼容配置 acme_domain）
  --acme-email EMAIL      Let's Encrypt 账号邮箱（默认 admin@<domain>）
  --acme-webroot DIR      ACME HTTP-01 验证目录（默认 /var/www/html）
  --acme-staging          使用 Let's Encrypt 测试环境（调试用）
  --panel bt|1panel       一键写入宝塔 / 1Panel 的 Nginx（OpenResty）站点配置并重载
  --panel-domain DOMAIN   面板站点域名（等同 --proxy-domain）
  --panel-conf-dir DIR    面板站点配置目录（默认自动探测；测试可覆盖）
  --zero-downtime         升级时通过 SO_REUSEPORT 并行启动候选版本、健康后再切换（默认开启）
  --allow-downtime        升级时允许短暂重启（旧版无 -reuseport 的 unit 首次升级会自动回退）
  --backup-remote DEST    备份后 rsync 同步到远端（如 user@host:/path）
  --backup-schedule TIME 安装每日定时备份（TIME 如 03:30；hourly 为每小时）
  --uninstall-backup      卸载前先创建最终备份（默认开启）
  --no-uninstall-backup   卸载前不创建最终备份
  --remove-user           卸载后删除系统用户（需无其他实例占用该用户）
  --purge-all             彻底卸载：--purge-data + --remove-user + 生成的反代配置
  -y, --yes               自动确认，不进入交互询问
  --version               显示安装脚本版本
  -h, --help              显示本帮助

示例：
  # 全新安装（SQLite，自动寻找同目录或 /tmp 下的 kernpad-linux-amd64）
  bash install.sh install --yes

  # 全新安装，使用 MySQL
  bash install.sh install --yes --driver mysql \
    --db-host 127.0.0.1 --db-port 3306 --db-name kernpad \
    --db-user kernpad --db-pass '你的强密码' --base-url https://blog.example.com

  # 升级到本脚本同目录的新二进制（升级前自动停止服务、备份）
  bash install.sh upgrade --yes

  # 只进入交互菜单，并指定隔离演示目录（不影响 /opt/kernpad）
  bash install.sh menu --app-dir /tmp/kernpad-demo --port 18083
  # 上述命令会自动使用独立服务 kernpad-demo.service，不会改动 kernpad.service

  # 升级并指定二进制
  bash install.sh upgrade --yes --binary /tmp/kernpad-linux-amd64

  # 回滚到最新备份
  bash install.sh rollback --yes

  # 全自动 HTTPS + 宝塔/1Panel 反向代理 + 零停机升级准备
  bash install.sh install --yes --panel 1panel --panel-domain blog.example.com \
    --acme-domain blog.example.com --acme-email admin@example.com --zero-downtime

  # 只申请/续期证书并更新 Nginx 配置
  bash install.sh cert --panel bt --proxy-domain blog.example.com --acme-domain blog.example.com

说明：
  - 已有安装升级时，脚本会自动保留现有 /opt/kernpad/kernpad.toml 与 systemd
    配置，不会覆盖你的数据库/端口等设置。
  - SQLite 升级备份会包含 data 目录里的数据库、媒体等（不含 cache/backups/logs）；
    MySQL / PostgreSQL 的数据库本身需在宝塔/1Panel 中单独备份，本脚本只备份
    程序、配置、主题与 data 目录中的文件。
  - 数据目录备份默认开启；如空间紧张可加 --no-data-backup。
  - 外置 MySQL/PostgreSQL 安装客户端（mysqldump/mysql、pg_dump/psql）后，备份会自动
    导出数据库到 db.sql.gz，回滚时自动恢复；SQLite 会用 sqlite3 做 quick_check（若已安装）。
  - 退出码：0 成功，1 一般失败，2 参数错误，3 预检失败，4 锁冲突，5 升级失败并回滚。
EOF
}

# ------------------------- 配置文件预加载 -------------------------
for ((_ci = 1; _ci <= $#; _ci++)); do
  if [[ "${!_ci}" == "--config" ]]; then
    _cj=$((_ci + 1))
    CONFIG_FILE="${!_cj:-}"
  fi
done
if [[ -n "$CONFIG_FILE" ]]; then
  [[ -r "$CONFIG_FILE" ]] || die "无法读取配置文件：$CONFIG_FILE"
  # shellcheck disable=SC1090
  set -a
  source "$CONFIG_FILE"
  set +a
  # 配置文件字段兼容（未在命令行指定的值会被后续参数覆盖）
  [[ -n "${APP_DIR:-}" ]] && APP_DIR="$APP_DIR"
  if [[ -n "${SHA256:-}" ]]; then EXPECTED_SHA256="$SHA256"; fi
  if [[ -n "${KERNPAD_SHA256:-}" ]]; then EXPECTED_SHA256="$KERNPAD_SHA256"; fi
  if [[ -n "${BACKUP_SCHEDULE:-}" && -z "${KERNPAD_BACKUP_SCHEDULE:-}" ]]; then KERNPAD_BACKUP_SCHEDULE="$BACKUP_SCHEDULE"; fi
  if [[ -n "${PROXY_DOMAIN:-}" && -z "${KERNPAD_PROXY_DOMAIN:-}" ]]; then KERNPAD_PROXY_DOMAIN="$PROXY_DOMAIN"; fi
  if [[ -n "${BACKUP_REMOTE:-}" && -z "${KERNPAD_BACKUP_REMOTE:-}" ]]; then KERNPAD_BACKUP_REMOTE="$BACKUP_REMOTE"; fi
fi
[[ -n "${KERNPAD_OFFLINE:-}" && "${KERNPAD_OFFLINE}" == "1" ]] && OFFLINE=1
[[ -n "${KERNPAD_ALLOW_DOWNGRADE:-}" && "${KERNPAD_ALLOW_DOWNGRADE}" == "1" ]] && ALLOW_DOWNGRADE=1
[[ -n "${KERNPAD_PROXY_DOMAIN:-}" ]] && PROXY_DOMAIN="${KERNPAD_PROXY_DOMAIN}"
[[ -n "${KERNPAD_PROXY_TYPE:-}" ]] && PROXY_TYPE="${KERNPAD_PROXY_TYPE}"
[[ -n "${KERNPAD_SSL_CERT:-}" ]] && SSL_CERT="${KERNPAD_SSL_CERT}"
[[ -n "${KERNPAD_SSL_KEY:-}" ]] && SSL_KEY="${KERNPAD_SSL_KEY}"
[[ -n "${KERNPAD_BACKUP_REMOTE:-}" ]] && BACKUP_REMOTE="${KERNPAD_BACKUP_REMOTE}"
[[ -n "${KERNPAD_BACKUP_SCHEDULE:-}" ]] && BACKUP_SCHEDULE="${KERNPAD_BACKUP_SCHEDULE}"
[[ -n "${KERNPAD_REMOVE_USER:-}" && "${KERNPAD_REMOVE_USER}" == "1" ]] && REMOVE_USER=1
[[ -n "${KERNPAD_PURGE_ALL:-}" && "${KERNPAD_PURGE_ALL}" == "1" ]] && PURGE_ALL=1
if [[ -n "${KERNPAD_ZERO_DOWNTIME:-}" && "${KERNPAD_ZERO_DOWNTIME}" == "1" ]]; then ZERO_DOWNTIME=1; fi
if [[ -n "${KERNPAD_ACME_STAGING:-}" && "${KERNPAD_ACME_STAGING}" == "1" ]]; then ACME_STAGING=1; fi
if [[ -n "${SERVICE:-}" && "$SERVICE" != "kernpad" ]]; then SERVICE_EXPLICIT=1; fi

# ------------------------- 参数解析 -------------------------
while [[ $# -gt 0 ]]; do
  case "$1" in
    menu|install|upgrade|status|backups|rollback|logs|uninstall|web|doctor|plan|list|backup|verify-backup|self-update|version|cert)
      ACTION="$1"; shift ;;
    --port)        PORT="${2:?--port 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --app-dir)     APP_DIR="${2:?--app-dir 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --service)     SERVICE="${2:?--service 需要一个参数}"; SERVICE_EXPLICIT=1; HAS_OPTS=1; shift 2 ;;
    --data-dir)    DATA_DIR="${2:?--data-dir 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --binary)      BINARY_SRC="${2:?--binary 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --base-url)    BASE_URL="${2:?--base-url 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --driver)      DRIVER="${2:?--driver 需要一个参数}"; DRIVER_SET=1; HAS_OPTS=1; shift 2 ;;
    --dsn)         DSN="${2:?--dsn 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-host)     DB_HOST="${2:?--db-host 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-port)     DB_PORT="${2:?--db-port 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-name)     DB_NAME="${2:?--db-name 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-user)     DB_USER="${2:?--db-user 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-pass)     DB_PASS="${2:?--db-pass 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --db-pass-file) DB_PASS_FILE="${2:?--db-pass-file 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --sha256)      EXPECTED_SHA256="${2:?--sha256 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --keep-backups) KEEP_BACKUPS="${2:?--keep-backups 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --no-auto-rollback) AUTO_ROLLBACK=0; HAS_OPTS=1; shift ;;
    --no-data-backup) SKIP_DATA_BACKUP=1; HAS_OPTS=1; shift ;;
    --purge-data)  PURGE_DATA=1; HAS_OPTS=1; shift ;;
    --web-port)    WEB_PORT="${2:?--web-port 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --dry-run|--plan) PLAN_ONLY=1; HAS_OPTS=1; shift ;;
    --json)        JSON_OUTPUT=1; shift ;;
    --config)      CONFIG_FILE="${2:?--config 需要一个参数}"; shift 2 ;;
    --allow-downgrade) ALLOW_DOWNGRADE=1; shift ;;
    --offline)     OFFLINE=1; shift ;;
    --bundle)      BUNDLE="${2:?--bundle 需要一个参数}"; HAS_OPTS=1; shift 2 ;;
    --sig)         SIG_FILE="${2:?--sig 需要一个参数}"; shift 2 ;;
    --pubkey)      PUBKEY_FILE="${2:?--pubkey 需要一个参数}"; shift 2 ;;
    --proxy-domain) PROXY_DOMAIN="${2:?--proxy-domain 需要一个参数}"; shift 2 ;;
    --proxy-type)  PROXY_TYPE="${2:?--proxy-type 需要一个参数}"; shift 2 ;;
    --acme-domain) ACME_DOMAIN="${2:?--acme-domain 需要一个参数}"; shift 2 ;;
    --acme-email)  ACME_EMAIL="${2:?--acme-email 需要一个参数}"; shift 2 ;;
    --acme-webroot) ACME_WEBROOT="${2:?--acme-webroot 需要一个参数}"; shift 2 ;;
    --acme-staging) ACME_STAGING=1; shift ;;
    --panel)       PANEL="${2:?--panel 需要一个参数（bt 或 1panel）}"; shift 2 ;;
    --panel-domain) PANEL_DOMAIN="${2:?--panel-domain 需要一个参数}"; PROXY_DOMAIN="$PANEL_DOMAIN"; shift 2 ;;
    --panel-conf-dir) PANEL_CONF_DIR="${2:?--panel-conf-dir 需要一个参数}"; shift 2 ;;
    --zero-downtime) ZERO_DOWNTIME=1; shift ;;
    --allow-downtime|--restart) ZERO_DOWNTIME=0; shift ;;
    --ssl-cert)    SSL_CERT="${2:?--ssl-cert 需要一个参数}"; shift 2 ;;
    --ssl-key)     SSL_KEY="${2:?--ssl-key 需要一个参数}"; shift 2 ;;
    --apply-proxy) APPLY_PROXY=1; shift ;;
    --backup-remote) BACKUP_REMOTE="${2:?--backup-remote 需要一个参数}"; shift 2 ;;
    --backup-schedule) BACKUP_SCHEDULE="${2:?--backup-schedule 需要一个参数}"; shift 2 ;;
    --since)       LOG_SINCE="${2:?--since 需要一个参数}"; shift 2 ;;
    --lines)       LOG_LINES="${2:?--lines 需要一个参数}"; shift 2 ;;
    --no-uninstall-backup) UNINSTALL_BACKUP=0; shift ;;
    --uninstall-backup) UNINSTALL_BACKUP=1; shift ;;
    --remove-user) REMOVE_USER=1; shift ;;
    --purge-all)   PURGE_ALL=1; PURGE_DATA=1; REMOVE_USER=1; shift ;;
    -y|--yes)      ASSUME_YES=1; HAS_OPTS=1; shift ;;
    --version)     echo "Kernpad 安装脚本（installer ${INSTALLER_VERSION}）"; exit 0 ;;
    -h|--help)     usage; exit 0 ;;
    --)            shift; break ;;
    -*)            die "未知选项：$1（用 --help 查看帮助）" ;;
    *)
      if [[ -z "$ARG1" ]]; then ARG1="$1"; shift; else die "多余参数：$1"; fi ;;
  esac
done

if [[ -z "$DB_PASS" && -n "${KERNPAD_DB_PASS:-}" ]]; then DB_PASS="$KERNPAD_DB_PASS"; fi
if [[ -z "$DSN" && -n "${KERNPAD_DSN:-}" ]]; then DSN="$KERNPAD_DSN"; fi
if [[ -z "$BINARY_SRC" && -n "${KERNPAD_BINARY:-}" ]]; then BINARY_SRC="$KERNPAD_BINARY"; fi
if [[ -n "$DB_PASS_FILE" ]]; then
  [[ -r "$DB_PASS_FILE" ]] || die "无法读取数据库密码文件：$DB_PASS_FILE"
  DB_PASS="$(head -n 1 "$DB_PASS_FILE" | tr -d '\r\n')"
fi
if [[ ! "$KEEP_BACKUPS" =~ ^[0-9]+$ ]]; then die "--keep-backups 必须是非负整数：$KEEP_BACKUPS"; fi
if [[ -n "$DB_PASS" && -z "$DB_PASS_FILE" && -z "${KERNPAD_DB_PASS:-}" ]]; then
  warn "建议改用 --db-pass-file 或 KERNPAD_DB_PASS，避免密码出现在命令历史/进程参数中。"
fi

if [[ -t 0 && "$ASSUME_YES" -eq 0 ]]; then
  INTERACTIVE=1
fi

# ------------------------- 基础检查 -------------------------
require_root() {
  [[ "$(id -u)" -eq 0 ]] || die "请使用 root 运行本脚本（宝塔/1Panel 终端通常已经是 root 用户）。"
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "缺少命令：$1"
}

check_deps() {
  require_root
  require_cmd systemctl
  require_cmd tar
  require_cmd install
  require_cmd useradd
  require_cmd sed
  require_cmd grep
  require_cmd date
  require_cmd readlink
  if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    die "需要 curl 或 wget 用于下载和健康检查，请先安装（例如：apt install -y curl 或 yum install -y curl）。"
  fi
}

is_safe_dir() {
  local d="$1"
  [[ -n "$d" && "$d" == /* ]] || return 1
  case "$d" in
    /|/bin|/boot|/dev|/etc|/home|/lib|/lib64|/opt|/proc|/root|/run|/sbin|/srv|/sys|/tmp|/usr|/var) return 1 ;;
  esac
  return 0
}

safe_rm_rf() {
  local d="$1"
  is_safe_dir "$d" || die "拒绝删除不安全的目录：$d"
  rm -rf -- "$d"
}

validate_port() {
  local p="$1"
  [[ "$p" =~ ^[0-9]+$ ]] || die "端口必须是数字：$p"
  (( p >= 1 && p <= 65535 )) || die "端口超出范围（1-65535）：$p"
}

validate_driver() {
  case "${1,,}" in
    sqlite) DRIVER="sqlite" ;;
    mysql|mariadb) DRIVER="mysql" ;;
    postgres|postgresql|pg) DRIVER="postgres" ;;
    *) die "不支持的数据库类型：$1（可选 sqlite / mysql / postgres）" ;;
  esac
}

validate_service_name() {
  local s="$1"
  [[ "$s" =~ ^[A-Za-z0-9][A-Za-z0-9_.@-]*$ ]] || die "systemd 服务名不合法：$s（只能包含字母、数字、-_.@）"
  [[ "$s" != *..* ]] || die "systemd 服务名不合法：$s"
}

resolve_service_name() {
  if [[ "$SERVICE_EXPLICIT" -eq 0 ]]; then
    if [[ "$APP_DIR" == "/opt/kernpad" ]]; then
      SERVICE="kernpad"
    else
      local base="${APP_DIR##*/}"
      base="${base#kernpad-}"
      base="$(printf '%s' "$base" | tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9_-]+/-/g; s/^-+//; s/-+$//')"
      [[ -n "$base" && "$base" != "kernpad" ]] || base="demo"
      SERVICE="kernpad-${base:0:40}"
    fi
  fi
  validate_service_name "$SERVICE"
  if [[ -z "${KERNPAD_SERVICE_USER:-}" && ( -z "$SERVICE_USER" || "$SERVICE_USER" == "kernpad" ) ]]; then
    if [[ "$SERVICE" == "kernpad" ]]; then
      SERVICE_USER="kernpad"
    else
      local ub="${SERVICE#kernpad-}"
      ub="$(printf '%s' "$ub" | tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9_-]+/-/g; s/^-+//; s/-+$//')"
      [[ -n "$ub" ]] || ub="app"
      SERVICE_USER="kernpad-${ub:0:23}"
    fi
  fi
  UNIT="/etc/systemd/system/${SERVICE}.service"
}

confirm() {
  local prompt="$1" ans=""
  [[ "$ASSUME_YES" -eq 1 ]] && return 0
  [[ "$INTERACTIVE" -eq 1 ]] || return 1
  read -r -p "$prompt [y/N]：" ans || return 1
  [[ "$ans" =~ ^([yY]|yes|YES|是)$ ]]
}

# ------------------------- 路径与配置探测 -------------------------
init_paths() {
  is_safe_dir "$APP_DIR" || die "不安全的 --app-dir：$APP_DIR（不能是根目录或系统顶层目录）"
  CONFIG="$APP_DIR/kernpad.toml"
  if [[ -z "$DATA_DIR" && -f "$CONFIG" ]]; then
    DATA_DIR="$(sed -nE 's/^[[:space:]]*data_dir[[:space:]]*=[[:space:]]*"([^"]+)".*/\1/p' "$CONFIG" | tail -1 || true)"
  fi
  if [[ -z "$DATA_DIR" ]]; then
    DATA_DIR="$APP_DIR/data"
  fi
  is_safe_dir "$DATA_DIR" || die "不安全的 --data-dir：$DATA_DIR"

  if [[ -f "$APP_DIR/bin/kernpad" ]]; then
    BIN="$APP_DIR/bin/kernpad"
  elif [[ -f "$APP_DIR/kernpad" ]]; then
    BIN="$APP_DIR/kernpad"
  else
    BIN="$APP_DIR/bin/kernpad"
  fi
}

detect_port() {
  if [[ -n "$PORT" ]]; then validate_port "$PORT"; return 0; fi
  local p=""
  if [[ -f "$CONFIG" ]]; then
    p="$(sed -nE 's/^[[:space:]]*addr[[:space:]]*=[[:space:]]*"[^"]*:([0-9]+)".*/\1/p' "$CONFIG" | tail -1 || true)"
  fi
  if [[ -z "$p" && -f "$UNIT" ]]; then
    p="$(grep -E 'ExecStart|KERNPAD_ADDR' "$UNIT" 2>/dev/null | grep -oE ':[0-9]{2,5}' | tail -1 | tr -d ':' || true)"
  fi
  PORT="${p:-8080}"
  validate_port "$PORT"
}

detect_existing() {
  if [[ -f "$BIN" || -f "$CONFIG" || -f "$UNIT" ]]; then
    EXISTING=1
  else
    EXISTING=0
  fi
}

current_driver() {
  local d=""
  if [[ -f "$CONFIG" ]]; then
    d="$(sed -nE 's/^[[:space:]]*db_driver[[:space:]]*=[[:space:]]*"([^"]+)".*/\1/p' "$CONFIG" | tail -1 || true)"
  fi
  if [[ -z "$d" && -f "$UNIT" ]]; then
    d="$(grep -oE 'KERNPAD_DB_DRIVER=[^ "]+' "$UNIT" 2>/dev/null | tail -1 | cut -d= -f2 || true)"
  fi
  echo "${d:-sqlite}"
}

escape_toml() {
  local s="$1"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  printf '%s' "$s"
}

current_version() {
  local b="${1:-$BIN}"
  if [[ -x "$b" ]]; then
    "$b" --version 2>/dev/null | head -1 || true
  else
    echo "未安装"
  fi
}

# ------------------------- 数据库配置（仅全新安装） -------------------------
configure_database() {
  if [[ "$DRIVER_SET" -eq 0 && -z "$DSN" && -z "$DB_HOST" && -z "$DB_PORT" && -z "$DB_NAME" && -z "$DB_USER" && -z "$DB_PASS" ]]; then
    if [[ "$INTERACTIVE" -eq 1 ]]; then
      echo
      echo "请选择数据库类型："
      echo "  1) SQLite（推荐：零配置、单文件，适合个人与中小站点）"
      echo "  2) MySQL / MariaDB（需先在宝塔/1Panel 或服务器上创建空库和用户）"
      echo "  3) PostgreSQL（需先创建空库和用户）"
      local dchoice=""
      read -r -p "请输入编号 [1]：" dchoice || true
      case "${dchoice:-1}" in
        1|sqlite|SQLite) DRIVER="sqlite" ;;
        2|mysql|MySQL|mariadb|MariaDB) DRIVER="mysql" ;;
        3|postgres|PostgreSQL|postgresql|pg) DRIVER="postgres" ;;
        *) die "无效的数据库选项：$dchoice" ;;
      esac
    else
      DRIVER="sqlite"
    fi
  else
    if [[ -z "$DRIVER" ]]; then
      die "使用外部数据库请同时通过 --driver 指定 mysql 或 postgres（SQLite 不需要 --db-* 或 --dsn）。"
    fi
  fi
  validate_driver "$DRIVER"

  if [[ "$DRIVER" == "sqlite" ]]; then
    if [[ -n "$DSN" ]]; then
      warn "SQLite 不需要 DSN，已忽略 --dsn。"
    fi
    DB_DSN=""
    return 0
  fi

  if [[ -n "$DSN" ]]; then
    DB_DSN="$DSN"
    return 0
  fi

  local defport="3306"
  [[ "$DRIVER" == "postgres" ]] && defport="5432"
  local host="${DB_HOST:-127.0.0.1}"
  local port="${DB_PORT:-$defport}"
  local name="${DB_NAME:-kernpad}"
  local user="${DB_USER:-kernpad}"
  local pass="${DB_PASS:-}"

  if [[ "$INTERACTIVE" -eq 1 ]]; then
    local x=""
    read -r -p "数据库主机 [$host]：" x || true; host="${x:-$host}"
    read -r -p "数据库端口 [$port]：" x || true; port="${x:-$port}"
    read -r -p "数据库名 [$name]：" x || true; name="${x:-$name}"
    read -r -p "数据库用户 [$user]：" x || true; user="${x:-$user}"
    if [[ -z "$pass" ]]; then
      read -r -s -p "数据库密码（不会回显）：" pass || true
      echo
    fi
  fi

  [[ "$port" =~ ^[0-9]+$ ]] || die "数据库端口必须是数字：$port"
  [[ -n "$name" && -n "$user" ]] || die "数据库名和用户不能为空。"
  [[ -n "$pass" ]] || die "缺少数据库密码：请传入 --db-pass 或 --dsn（交互模式会提示输入）。"

  if [[ "$DRIVER" == "mysql" ]]; then
    DB_DSN="${user}:${pass}@tcp(${host}:${port})/${name}?charset=utf8mb4&parseTime=false&multiStatements=true&loc=UTC"
  else
    DB_DSN="postgres://${user}:${pass}@${host}:${port}/${name}?sslmode=disable"
  fi
  preflight_external_db "$host" "$port" "$user" "$name"
  say "数据库：$DRIVER  主机：$host:$port  库：$name  用户：$user"
}

write_config() {
  local addr="127.0.0.1:${PORT}"
  local tmp="$APP_DIR/.kernpad.toml.tmp"
  mkdir -p "$APP_DIR"
  {
    echo "# Kernpad 配置文件（由 install.sh 生成，可按需修改）"
    echo "addr = \"$(escape_toml "$addr")\""
    echo "data_dir = \"$(escape_toml "$DATA_DIR")\""
    echo "db_driver = \"$(escape_toml "$DRIVER")\""
    if [[ "$DRIVER" != "sqlite" ]]; then
      echo "dsn = \"$(escape_toml "$DB_DSN")\""
    fi
    if [[ -n "$BASE_URL" ]]; then
      echo "base_url = \"$(escape_toml "$BASE_URL")\""
    fi
  } > "$tmp"
  chmod 600 "$tmp"
  mv -f "$tmp" "$CONFIG"
  chown "$SERVICE_USER:$SERVICE_USER" "$CONFIG" 2>/dev/null || true
  ok "已写入配置：$CONFIG"
}

write_unit() {
  local tmp="/etc/systemd/system/.${SERVICE}.service.tmp"
  mkdir -p /etc/systemd/system
  cat > "$tmp" <<EOF
[Unit]
Description=Kernpad CMS (${SERVICE})
After=network.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
WorkingDirectory=${APP_DIR}
ExecStart=${BIN} -addr 127.0.0.1:${PORT} -config ${CONFIG} -reuseport
Environment=KERNPAD_DATA_DIR=${DATA_DIR}
Environment=KERNPAD_ADDR=127.0.0.1:${PORT}
Environment=KERNPAD_CONFIG=${CONFIG}
Restart=on-failure
RestartSec=3
LimitNOFILE=65536
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictRealtime=true
RestrictSUIDSGID=true
RestrictNamespaces=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
ReadWritePaths=${APP_DIR} ${DATA_DIR}

[Install]
WantedBy=multi-user.target
EOF
  chmod 644 "$tmp"
  mv -f "$tmp" "$UNIT"
  ok "已写入 systemd 服务：$UNIT"
}

ensure_user_dirs() {
  if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
    useradd --system --home-dir "$APP_DIR" --shell /usr/sbin/nologin "$SERVICE_USER" 2>/dev/null \
      || useradd --system --home-dir "$APP_DIR" --shell /sbin/nologin "$SERVICE_USER"
    ok "已创建系统用户：$SERVICE_USER"
  fi
  mkdir -p "$(dirname "$BIN")" "$(dirname "$DATA_DIR")" "$DATA_DIR" "$APP_DIR/themes" "$APP_DIR/logs" "$APP_DIR/installer-backups"
  # 只授权程序运行需要的目录；installer-backups 保持仅 root 可读，
  # 避免旧数据库/配置文件备份泄露给站点进程。
  chown "$SERVICE_USER:$SERVICE_USER" "$APP_DIR" "$DATA_DIR" 2>/dev/null || true
  chown -R "$SERVICE_USER:$SERVICE_USER" "$DATA_DIR" "$APP_DIR/themes" "$APP_DIR/logs" 2>/dev/null || true
}

# ------------------------- 二进制与下载 -------------------------
download_to() {
  local url="$1" dst="$2"
  if [[ "$OFFLINE" -eq 1 ]]; then
    die "离线模式禁止下载：$url。请使用 --binary 指定本地文件，或 --bundle 指定离线包。"
  fi
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 2 --connect-timeout 15 --max-time 600 -o "$dst" "$url"
  else
    wget -O "$dst" --timeout=30 --tries=2 "$url"
  fi
}

find_local_binary() {
  local c
  for c in \
    "$SCRIPT_DIR/kernpad-linux-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')" \
    "$SCRIPT_DIR/kernpad-linux-arm64" \
    "$SCRIPT_DIR/kernpad-linux-amd64" \
    "$SCRIPT_DIR/../kernpad-linux-amd64" \
    "$SCRIPT_DIR/../dist/kernpad-linux-amd64" \
    "$SCRIPT_DIR/../dist/kernpad-linux-arm64" \
    "/tmp/kernpad-linux-amd64" \
    "/tmp/kernpad-deploy/kernpad-linux-amd64" \
    "$PWD/kernpad-linux-amd64"; do
    if [[ -f "$c" ]]; then
      readlink -f "$c" 2>/dev/null || echo "$c"
      return 0
    fi
  done
  return 1
}

verify_signature() {
  local file="$1"
  [[ -n "$SIG_FILE" ]] || return 0
  [[ -n "$PUBKEY_FILE" ]] || die "使用 --sig 时必须同时提供 --pubkey 公钥文件。"
  [[ -f "$SIG_FILE" ]] || die "找不到签名文件：$SIG_FILE"
  [[ -f "$PUBKEY_FILE" ]] || die "找不到公钥文件：$PUBKEY_FILE"
  if command -v minisign >/dev/null 2>&1; then
    minisign -Vm "$file" -p "$PUBKEY_FILE" -x "$SIG_FILE" >/dev/null || die "minisign 签名校验失败：$file"
    ok "minisign 签名校验通过"
  elif command -v cosign >/dev/null 2>&1; then
    cosign verify-blob --key "$PUBKEY_FILE" --signature "$SIG_FILE" "$file" >/dev/null 2>&1 || die "cosign 签名校验失败：$file"
    ok "cosign 签名校验通过"
  else
    die "使用 --sig 需要 minisign 或 cosign 命令，请先安装验签工具。"
  fi
}

# version_key prints "epoch major minor patch" zero-padded for comparison.
# The project reset its version line from 22.x to 1.0.0, so legacy 3.x–22.x
# builds (including 9.0.0 and 20.x–22.x) belong to an older epoch and must
# upgrade cleanly to the current 1.x+ line.
version_key() {
  local v major minor patch
  v="$(printf '%s' "$1" | sed -E 's/^[^0-9]*//; s/[-+].*$//')"
  IFS=. read -r major minor patch _ <<< "$v"
  [[ "$major" =~ ^[0-9]+$ ]] || major=0
  [[ "$minor" =~ ^[0-9]+$ ]] || minor=0
  [[ "$patch" =~ ^[0-9]+$ ]] || patch=0
  local epoch=1
  if (( major >= 3 && major <= 22 )); then epoch=0; fi
  printf '%d %09d %09d %09d' "$epoch" "$major" "$minor" "$patch"
}

version_lt() {
  local ka kb
  ka="$(version_key "$1")"
  kb="$(version_key "$2")"
  [[ "$ka" != "$kb" && "$ka" < "$kb" ]]
}

verify_binary() {
  local file="$1" expected="$EXPECTED_SHA256" sidecar=""
  if [[ -z "$expected" && -f "${file}.sha256" ]]; then
    sidecar="${file}.sha256"
    expected="$(awk 'NR==1 {print $1}' "$sidecar" 2>/dev/null || true)"
  fi
  if [[ -n "$expected" ]]; then
    expected="$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
    [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || die "SHA-256 格式不正确：$expected"
    local actual=""
    if command -v sha256sum >/dev/null 2>&1; then
      actual="$(sha256sum "$file" | awk '{print $1}')"
    elif command -v shasum >/dev/null 2>&1; then
      actual="$(shasum -a 256 "$file" | awk '{print $1}')"
    else
      die "缺少 sha256sum / shasum，无法校验安装包。"
    fi
    [[ "$actual" == "$expected" ]] || die "SHA-256 校验失败：文件可能损坏或被篡改（期望 $expected，实际 $actual）"
    ok "SHA-256 校验通过：$file"
  else
    warn "未提供 --sha256 且未找到 ${file}.sha256，跳过安装包完整性校验。"
  fi
  if command -v file >/dev/null 2>&1 && ! file -b "$file" 2>/dev/null | grep -qi 'ELF'; then
    die "待安装文件不是 Linux ELF 可执行文件：$file（请确认上传的是 Linux 二进制）"
  fi
  verify_signature "$file"
}

preflight() {
  local app_parent avail need_kb data_kb bin_kb=0
  require_cmd df
  mkdir -p "$(dirname "$APP_DIR")" 2>/dev/null || true
  avail="$(df -Pk "$(dirname "$APP_DIR")" 2>/dev/null | awk 'NR==2 {print $4}' || true)"
  [[ "$avail" =~ ^[0-9]+$ ]] || avail=0
  data_kb=0
  [[ -d "$DATA_DIR" ]] && data_kb="$(du -sk "$DATA_DIR" 2>/dev/null | awk '{print $1}' || true)"
  [[ "$data_kb" =~ ^[0-9]+$ ]] || data_kb=0
  if [[ -f "$SRC_BIN" ]]; then
    bin_kb="$(( ($(stat -c %s "$SRC_BIN" 2>/dev/null || echo 0) + 1023) / 1024 ))"
  fi
  need_kb=$(( data_kb + bin_kb * 2 + 20480 ))
  if (( avail > 0 && avail < need_kb )); then
    die "磁盘空间不足：可用 $((avail / 1024)) MB，预计至少需要 $((need_kb / 1024)) MB（安装包/旧版二进制/升级备份）。"
  fi
  ok "磁盘空间预检通过（可用 $((avail / 1024)) MB）"
  if [[ -r /proc/meminfo ]]; then
    local mem_kb mem_mb
    mem_kb="$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo 2>/dev/null || echo 0)"
    [[ "$mem_kb" =~ ^[0-9]+$ ]] || mem_kb=0
    mem_mb=$((mem_kb / 1024))
    if (( mem_mb > 0 && mem_mb < 128 )); then
      die "可用内存不足：当前约 ${mem_mb} MB，至少需要 128 MB 可用内存（建议 512 MB 以上）。"
    elif (( mem_mb > 0 && mem_mb < 256 )); then
      warn "可用内存偏少：约 ${mem_mb} MB，建议至少 512 MB 以保证数据库与后台稳定。"
    else
      ok "内存预检通过（可用约 ${mem_mb} MB）"
    fi
  fi
  if [[ -e "$DATA_DIR" && ! -w "$DATA_DIR" ]]; then
    die "数据目录不可写：$DATA_DIR（请检查属主与权限）。"
  fi
  local data_parent=""
  data_parent="$(dirname "$DATA_DIR")"
  if [[ ! -e "$DATA_DIR" && -e "$data_parent" && ! -w "$data_parent" ]]; then
    die "无法创建数据目录：$data_parent 不可写。"
  fi
  ok "数据目录预检通过：$DATA_DIR"
  if [[ ! -d /run/systemd/system ]]; then
    warn "未检测到运行中的 systemd（/run/systemd/system）。本脚本依赖 systemd 管理服务，容器环境请使用 Docker 部署包。"
  fi
  if [[ "$EXISTING" -eq 0 ]]; then
    local busy=0
    if command -v ss >/dev/null 2>&1; then
      ss -ltn 2>/dev/null | awk '{print $4}' | grep -Eq "[:.]${PORT}$" && busy=1
    elif command -v lsof >/dev/null 2>&1; then
      lsof -nP -iTCP:"${PORT}" -sTCP:LISTEN >/dev/null 2>&1 && busy=1
    else
      warn "缺少 ss / lsof，跳过端口占用检查。"
    fi
    (( busy == 0 )) || die "端口 ${PORT} 已被占用，请先停止占用进程或使用 --port 指定其他端口。"
    ok "端口预检通过：${PORT} 空闲"
  fi
}

preflight_external_db() {
  [[ "$DRIVER" != "sqlite" ]] || return 0
  [[ -n "$DB_DSN" ]] || return 0
  if command -v timeout >/dev/null 2>&1; then
    if ! timeout 5 bash -c ":</dev/tcp/${1}/${2}" >/dev/null 2>&1; then
      die "${DRIVER} 数据库端口不可达：${1}:${2}。请检查数据库服务、防火墙及监听地址。"
    fi
    ok "${DRIVER} 数据库端口连通：${1}:${2}"
  fi
  if [[ "$DRIVER" == "mysql" ]]; then
    if command -v mysqladmin >/dev/null 2>&1; then
      if ! MYSQL_PWD="$DB_PASS" mysqladmin ping -h "$1" -P "$2" -u "$3" --connect-timeout=5 >/dev/null 2>&1; then
        die "MySQL 连通性检查失败：无法连接 ${1}:${2} 或账号密码错误（请先创建空库与用户）。"
      fi
      ok "MySQL 连通性检查通过"
    else
      warn "未找到 mysqladmin，跳过 MySQL 连通性预检。"
    fi
  else
    if command -v pg_isready >/dev/null 2>&1; then
      if ! pg_isready -h "$1" -p "$2" -U "$3" -d "$4" -t 5 >/dev/null 2>&1; then
        die "PostgreSQL 连通性检查失败：${1}:${2} 无法连接或服务未启动。"
      fi
      ok "PostgreSQL 连通性检查通过"
    else
      warn "未找到 pg_isready，跳过 PostgreSQL 连通性预检。"
    fi
  fi
}

resolve_binary() {
  local src="$BINARY_SRC"
  if [[ -n "$BUNDLE" ]]; then
    [[ -f "$BUNDLE" ]] || die "找不到离线包：$BUNDLE"
    TMP_DIR="$(mktemp -d)"
    tar -xzf "$BUNDLE" -C "$TMP_DIR" || die "离线包解压失败：$BUNDLE"
    local found=""
    found="$(find "$TMP_DIR" -type f \( -name 'kernpad' -o -name 'kernpad-linux-*' \) | head -1 || true)"
    [[ -n "$found" ]] || die "离线包中未找到 kernpad 二进制：$BUNDLE"
    if [[ -z "$src" ]]; then src="$found"; fi
    if [[ -z "$BINARY_SRC" && -f "$TMP_DIR/install.sh" ]]; then
      SCRIPT_DIR="$TMP_DIR"
    fi
  fi
  if [[ -z "$src" ]]; then
    local cand=""
    cand="$(find_local_binary || true)"
    if [[ -n "$cand" ]]; then
      if [[ "$INTERACTIVE" -eq 1 ]]; then
        say "发现本地二进制：$cand"
        if confirm "使用它安装/升级？"; then
          src="$cand"
        fi
      else
        src="$cand"
      fi
    fi
  fi

  if [[ -z "$src" && "$INTERACTIVE" -eq 1 ]]; then
    local ans=""
    if [[ -f "$BIN" ]]; then
      while true; do
        read -r -p "请输入新版本二进制路径或 URL（留空则使用当前程序重新部署）：" ans || true
        src="${ans:-$BIN}"
        break
      done
    else
      while true; do
        read -r -p "请输入 Kernpad Linux 二进制文件路径或下载 URL：" ans || true
        if [[ -n "$ans" ]]; then src="$ans"; break; fi
        echo "不能为空：请先把 kernpad-linux-amd64 上传到本脚本同目录或 /tmp，或直接填写下载地址。"
      done
    fi
  fi

  if [[ -z "$src" && -f "$BIN" ]]; then
    src="$BIN"
  fi
  [[ -n "$src" ]] || die "找不到 Kernpad 二进制。请使用 --binary 指定路径/URL，或把 kernpad-linux-amd64 放到脚本同目录、/tmp。"

  if [[ "$src" =~ ^https?:// ]]; then
    if [[ -n "$BUNDLE" ]]; then die "离线包模式不能同时使用 URL 二进制。"; fi
    TMP_DIR="$(mktemp -d)"
    say "正在下载：$src"
    download_to "$src" "$TMP_DIR/kernpad.new" || die "下载失败：$src"
    src="$TMP_DIR/kernpad.new"
  fi
  [[ -f "$src" ]] || die "找不到二进制文件：$src"
  chmod +x "$src" 2>/dev/null || true
  verify_binary "$src"
  SRC_BIN="$src"
  local ver=""
  ver="$("$src" --version 2>/dev/null | head -1 || true)"
  [[ -n "$ver" ]] || die "待安装文件无法执行 --version，可能不是有效的 Kernpad Linux 二进制：$src"
  NEW_VERSION="$ver"
  if [[ -x "$BIN" ]]; then
    local cur=""
    cur="$(current_version "$BIN")"
    if [[ -n "$cur" && "$cur" != "未安装" ]] && version_lt "$NEW_VERSION" "$cur"; then
      if [[ "$ALLOW_DOWNGRADE" -eq 1 ]]; then
        warn "检测到版本降级：$cur → $NEW_VERSION（已按 --allow-downgrade 允许）。"
      else
        die "检测到版本降级：当前 $cur，待安装 $NEW_VERSION。默认禁止降级（可能不兼容数据库结构）；如确需降级请加 --allow-downgrade。"
      fi
    fi
  fi
  if [[ "$(uname -m)" != "x86_64" ]]; then
    say "检测到 CPU 架构：$(uname -m)（请确认下载的是对应架构的 Linux 二进制）"
  fi
  say "待安装程序：$src（$NEW_VERSION）"
}

mark_update_pending() {
  local dir="${DATA_DIR:-/opt/kernpad/data}"
  mkdir -p "$dir" 2>/dev/null || true
  date -u +%Y-%m-%dT%H:%M:%SZ > "$dir/update.pending" 2>/dev/null || true
}

install_binary() {
  mkdir -p "$(dirname "$BIN")"
  local same=0
  if [[ -f "$BIN" ]]; then
    local s1 s2
    s1="$(readlink -f "$SRC_BIN" 2>/dev/null || echo "$SRC_BIN")"
    s2="$(readlink -f "$BIN" 2>/dev/null || echo "$BIN")"
    [[ "$s1" == "$s2" ]] && same=1
  fi
  if [[ "$same" -eq 1 ]]; then
    say "待安装程序与当前二进制相同，跳过复制。"
    chown "$SERVICE_USER:$SERVICE_USER" "$BIN" 2>/dev/null || true
    return 0
  fi
  local tmp="${BIN}.new.$$"
  cp -f "$SRC_BIN" "$tmp" || die "复制新版本二进制失败（请检查磁盘空间）。"
  chmod 0755 "$tmp"
  chown "$SERVICE_USER:$SERVICE_USER" "$tmp" 2>/dev/null || true
  mark_update_pending
  mv -f "$tmp" "$BIN"
  ok "已安装程序：$BIN"
}

# ------------------------- 外置数据库备份 / 恢复 -------------------------
load_db_conn() {
  local cfg="${1:-$CONFIG}"
  DB_P_DRIVER="$(current_driver)"
  DB_P_HOST=""; DB_P_PORT=""; DB_P_NAME=""; DB_P_USER=""; DB_P_PASS=""
  [[ "$DB_P_DRIVER" != "sqlite" ]] || return 0
  local dsn=""
  if [[ -f "$cfg" ]]; then
    dsn="$(sed -nE 's/^[[:space:]]*dsn[[:space:]]*=[[:space:]]*"([^"]*)".*/\1/p' "$cfg" | tail -1 || true)"
    dsn="$(printf '%s' "$dsn" | sed 's/\\"/"/g')"
  fi
  if [[ -z "$dsn" && -n "${DB_DSN:-}" ]]; then dsn="$DB_DSN"; fi
  if [[ "$DB_P_DRIVER" == "mysql" ]]; then
    if [[ "$dsn" =~ ^([^:]+):(.*)@tcp\(([^:]+):([0-9]+)\)/([^?]+) ]]; then
      DB_P_USER="${BASH_REMATCH[1]}"; DB_P_PASS="${BASH_REMATCH[2]}"
      DB_P_HOST="${BASH_REMATCH[3]}"; DB_P_PORT="${BASH_REMATCH[4]}"; DB_P_NAME="${BASH_REMATCH[5]}"
    fi
  else
    if [[ "$dsn" =~ ^postgres(ql)?://([^:]+):(.*)@([^:/]+):([0-9]+)/([^?]+) ]]; then
      DB_P_USER="${BASH_REMATCH[2]}"; DB_P_PASS="${BASH_REMATCH[3]}"
      DB_P_HOST="${BASH_REMATCH[4]}"; DB_P_PORT="${BASH_REMATCH[5]}"; DB_P_NAME="${BASH_REMATCH[6]}"
    fi
  fi
  if [[ -z "$DB_P_HOST" && -n "${DB_HOST:-}" ]]; then
    DB_P_HOST="$DB_HOST"; DB_P_PORT="${DB_PORT:-}"; DB_P_NAME="${DB_NAME:-}"; DB_P_USER="${DB_USER:-}"; DB_P_PASS="${DB_PASS:-}"
  fi
  DB_P_HOST="${DB_P_HOST:-127.0.0.1}"
  if [[ -z "$DB_P_PORT" ]]; then
    [[ "$DB_P_DRIVER" == "mysql" ]] && DB_P_PORT=3306 || DB_P_PORT=5432
  fi
  return 0
}

backup_external_db() {
  local dest="$1" driver=""
  driver="$(current_driver)"
  [[ "$driver" != "sqlite" ]] || return 3
  load_db_conn "$CONFIG"
  if [[ -z "$DB_P_NAME" || -z "$DB_P_USER" || -z "$DB_P_HOST" ]]; then
    warn "无法从配置解析 ${driver} 连接信息，跳过数据库备份。"
    return 2
  fi
  if [[ "$driver" == "mysql" ]]; then
    if ! command -v mysqldump >/dev/null 2>&1; then
      warn "未找到 mysqldump，跳过 MySQL 数据库备份（请安装 mysql-client / mariadb-client）。"
      return 2
    fi
    say "导出 MySQL 数据库 ${DB_P_NAME}@${DB_P_HOST}:${DB_P_PORT}…"
    if ! ( MYSQL_PWD="$DB_P_PASS" mysqldump --single-transaction --quick --routines --triggers \
        -h "$DB_P_HOST" -P "$DB_P_PORT" -u "$DB_P_USER" "$DB_P_NAME" 2>/dev/null | gzip -c > "$dest/db.sql.gz" ); then
      rm -f "$dest/db.sql.gz"
      return 1
    fi
  else
    if ! command -v pg_dump >/dev/null 2>&1; then
      warn "未找到 pg_dump，跳过 PostgreSQL 数据库备份（请安装 postgresql-client）。"
      return 2
    fi
    say "导出 PostgreSQL 数据库 ${DB_P_NAME}@${DB_P_HOST}:${DB_P_PORT}…"
    if ! ( PGPASSWORD="$DB_P_PASS" pg_dump -h "$DB_P_HOST" -p "$DB_P_PORT" -U "$DB_P_USER" \
        -d "$DB_P_NAME" --no-owner --no-privileges 2>/dev/null | gzip -c > "$dest/db.sql.gz" ); then
      rm -f "$dest/db.sql.gz"
      return 1
    fi
  fi
  if [[ ! -s "$dest/db.sql.gz" ]]; then
    rm -f "$dest/db.sql.gz"
    warn "${driver} 数据库导出结果为空。"
    return 1
  fi
  ok "已导出 ${driver} 数据库备份：$dest/db.sql.gz"
  return 0
}

restore_external_db() {
  local bdir="$1" driver=""
  [[ -f "$bdir/db.sql.gz" ]] || return 0
  driver="$(current_driver)"
  [[ "$driver" != "sqlite" ]] || return 0
  load_db_conn "$CONFIG"
  if [[ "$driver" == "mysql" ]]; then
    command -v mysql >/dev/null 2>&1 || { warn "未找到 mysql 客户端，无法自动恢复数据库备份，请手工导入 $bdir/db.sql.gz"; return 1; }
    say "恢复 MySQL 数据库 ${DB_P_NAME}@${DB_P_HOST}:${DB_P_PORT}…"
    if ! gzip -dc "$bdir/db.sql.gz" | MYSQL_PWD="$DB_P_PASS" mysql -h "$DB_P_HOST" -P "$DB_P_PORT" -u "$DB_P_USER" "$DB_P_NAME"; then
      warn "MySQL 数据库恢复失败。"
      return 1
    fi
  else
    command -v psql >/dev/null 2>&1 || { warn "未找到 psql 客户端，无法自动恢复数据库备份，请手工导入 $bdir/db.sql.gz"; return 1; }
    say "恢复 PostgreSQL 数据库 ${DB_P_NAME}@${DB_P_HOST}:${DB_P_PORT}…"
    if ! gzip -dc "$bdir/db.sql.gz" | PGPASSWORD="$DB_P_PASS" psql -h "$DB_P_HOST" -p "$DB_P_PORT" -U "$DB_P_USER" -d "$DB_P_NAME" -v ON_ERROR_STOP=1 >/dev/null; then
      warn "PostgreSQL 数据库恢复失败。"
      return 1
    fi
  fi
  ok "已恢复 ${driver} 数据库备份。"
  return 0
}

sqlite_db_file() {
  local db=""
  if [[ -d "$DATA_DIR" ]]; then
    db="$(find "$DATA_DIR" -maxdepth 3 -type f \( -name 'kernpad.db' -o -name '*.sqlite' -o -name '*.sqlite3' \) 2>/dev/null | head -1 || true)"
    if [[ -z "$db" ]]; then
      db="$(find "$DATA_DIR" -maxdepth 2 -type f -name '*.db' ! -name '*-wal' ! -name '*-shm' 2>/dev/null | head -1 || true)"
    fi
  fi
  printf '%s' "$db"
}

sqlite_integrity_check() {
  local db=""
  db="$(sqlite_db_file)"
  [[ -n "$db" ]] || { warn "未在数据目录找到 SQLite 数据库文件，跳过完整性检查。"; return 0; }
  if ! command -v sqlite3 >/dev/null 2>&1; then
    warn "未找到 sqlite3 命令，跳过 SQLite 完整性检查（可安装 sqlite3 以启用）。"
    return 0
  fi
  local res=""
  res="$(sqlite3 "$db" "PRAGMA quick_check;" 2>&1 || true)"
  if [[ "$res" == "ok" ]]; then
    ok "SQLite 完整性检查通过（quick_check=ok）"
    return 0
  fi
  warn "SQLite 完整性检查未通过：$res"
  return 1
}

# ------------------------- 备份与健康检查 -------------------------
create_backup() {
  local ts dest dname dparent
  local has_db=0 db_rc=0
  ts="$(date +%Y%m%d-%H%M%S)"
  dest="$APP_DIR/installer-backups/$ts"
  local suffix=1 base="$dest"
  while [[ -e "$dest" ]]; do dest="${base}-${suffix}"; suffix=$((suffix + 1)); done
  mkdir -p "$dest"
  chmod 700 "$dest"
  ok "创建升级前备份：$dest"

  [[ -f "$BIN" ]] && { cp -a "$BIN" "$dest/kernpad" || return 1; }
  local has_config=0 has_unit=0 has_data=0 has_themes=0
  if [[ -f "$CONFIG" ]]; then
    cp -a "$CONFIG" "$dest/kernpad.toml" || return 1
    has_config=1
  fi
  if [[ -f "$UNIT" ]]; then
    cp -a "$UNIT" "$dest/kernpad.service" || return 1
    has_unit=1
  fi
  if [[ -d "$APP_DIR/themes" ]]; then
    tar -czf "$dest/themes.tar.gz" -C "$APP_DIR" themes || return 1
    has_themes=1
  fi
  if [[ -d "$DATA_DIR" && "$SKIP_DATA_BACKUP" -eq 0 ]]; then
    say "备份数据目录（不含 cache、backups、logs）…"
    dparent="$(dirname "$DATA_DIR")"
    dname="$(basename "$DATA_DIR")"
    tar -czf "$dest/data.tar.gz" -C "$dparent" \
      --exclude="$dname/cache" --exclude="$dname/backups" --exclude="$dname/logs" \
      "$dname" || return 1
    has_data=1
  fi
  if [[ "$SKIP_DATA_BACKUP" -eq 1 ]]; then
    warn "已按 --no-data-backup 跳过数据目录备份（只备份程序、配置、主题）。"
  fi
  # SQLite 完整性检查（可用时）
  if [[ "$(current_driver)" == "sqlite" && "$SKIP_DATA_BACKUP" -eq 0 ]]; then
    sqlite_integrity_check || return 1
  fi
  # 外置数据库逻辑备份
  if [[ "$(current_driver)" != "sqlite" ]]; then
    set +e
    backup_external_db "$dest"
    db_rc=$?
    set -e
    if [[ "$db_rc" -eq 0 ]]; then
      has_db=1
    elif [[ "$db_rc" -eq 1 ]]; then
      warn "外置数据库备份失败，已中止备份（避免升级后无法恢复数据库）。"
      rm -f "$dest/db.sql.gz"
      return 1
    else
      warn "本次备份未包含外置数据库数据（${DB_P_DRIVER:-$(current_driver)}）。回滚数据库需要手动导入。"
      has_db=0
    fi
  fi

  OLD_VERSION="$(current_version "$BIN")"
  {
    printf 'BACKUP_VERSION=%q\n' "1"
    printf 'CREATED_AT=%q\n' "$ts"
    printf 'APP_DIR=%q\n' "$APP_DIR"
    printf 'BIN_PATH=%q\n' "$BIN"
    printf 'CONFIG_PATH=%q\n' "$CONFIG"
    printf 'UNIT_PATH=%q\n' "$UNIT"
    printf 'DATA_DIR=%q\n' "$DATA_DIR"
    printf 'OLD_VERSION=%q\n' "$OLD_VERSION"
    printf 'DB_DRIVER=%q\n' "$(current_driver)"
    printf 'HAS_CONFIG=%q\n' "$has_config"
    printf 'HAS_UNIT=%q\n' "$has_unit"
    printf 'HAS_DATA=%q\n' "$has_data"
    printf 'HAS_THEMES=%q\n' "$has_themes"
    printf 'HAS_DB=%q\n' "$has_db"
  } > "$dest/manifest.env" || return 1
  if ( cd "$dest" && find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\0' | sort -z | xargs -0 -r sha256sum > SHA256SUMS ); then
    ok "已生成备份校验清单：$dest/SHA256SUMS"
  else
    warn "生成备份校验清单失败，回滚时将跳过完整性校验。"
  fi
  BACKUP_DIR="$dest"
  prune_backups
  if [[ -n "$BACKUP_REMOTE" ]]; then
    sync_backup_remote "$dest" || warn "远端备份同步失败：$BACKUP_REMOTE"
  fi
  ok "备份完成：$dest"
}

sync_backup_remote() {
  local src="$1" dest="$2"
  [[ -n "$dest" ]] || dest="$BACKUP_REMOTE"
  [[ -n "$dest" ]] || return 0
  if command -v rsync >/dev/null 2>&1; then
    say "同步备份到远端：$dest…"
    [[ "$dest" == *:* ]] || mkdir -p "$dest" 2>/dev/null || true
    rsync -a --partial "$src/" "$dest/$(basename "$src")/" || return 1
    ok "远端备份同步完成"
  elif command -v scp >/dev/null 2>&1; then
    say "同步备份到远端（scp）：$dest…"
    scp -r "$src" "$dest/" || return 1
    ok "远端备份同步完成"
  else
    warn "未找到 rsync / scp，无法同步远端备份：$dest"
    return 1
  fi
}

prune_backups() {
  [[ "$KEEP_BACKUPS" -gt 0 ]] || return 0
  local dir="$APP_DIR/installer-backups" d i=0
  while IFS= read -r d; do
    [[ -n "$d" ]] || continue
    i=$((i + 1))
    if (( i > KEEP_BACKUPS )); then
      rm -rf -- "$dir/$d"
      say "已清理旧备份：$d（保留最近 $KEEP_BACKUPS 个）"
    fi
  done < <(list_backups)
}

health_check() {
  local p="${1:-$PORT}"
  local url="http://127.0.0.1:${p}/healthz"
  local i
  for i in $(seq 1 30); do
    if command -v curl >/dev/null 2>&1; then
      if curl -fsS --max-time 2 "$url" >/dev/null 2>&1; then return 0; fi
    else
      if wget -q -T 2 -O /dev/null "$url" >/dev/null 2>&1; then return 0; fi
    fi
    sleep 0.5
  done
  return 1
}

print_health() {
  local url="http://127.0.0.1:${PORT}/healthz"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 5 "$url" || return 1
  else
    wget -q -T 5 -O - "$url" || return 1
  fi
  echo
}

http_ok() {
  local url="$1" code=""
  if command -v curl >/dev/null 2>&1; then
    code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "$url" 2>/dev/null || true)"
  elif command -v wget >/dev/null 2>&1; then
    if wget -q -T 5 -O /dev/null "$url" >/dev/null 2>&1; then code=200; else code=000; fi
  fi
  [[ "$code" =~ ^[23][0-9][0-9]$ ]]
}

health_check_deep() {
  local p="${1:-$PORT}"
  local base="http://127.0.0.1:${p}"
  health_check "$p" || return 1
  http_ok "${base}/" || { warn "首页健康检查失败：${base}/"; return 1; }
  http_ok "${base}/admin/" || { warn "后台健康检查失败：${base}/admin/"; return 1; }
  local h=""
  h="$(print_health 2>/dev/null || true)"
  if [[ -n "$h" ]] && printf '%s' "$h" | grep -q '"status"[[:space:]]*:[[:space:]]*"ok"'; then
    return 0
  fi
  warn "健康检查返回异常：$h"
  return 1
}

render_nginx_proxy_file() {
  local file="$1" domain="$2" port="$3" cert="${4:-}" key="${5:-}"
  mkdir -p "$(dirname "$file")"
  {
    echo "# Kernpad Nginx 反向代理配置（install.sh 生成）"
    echo "upstream kernpad_${SERVICE} { server 127.0.0.1:${port}; keepalive 16; }"
    if [[ -n "$cert" ]]; then
      echo "server {"
      echo "    listen 80;"
      echo "    server_name ${domain};"
      echo "    location ^~ /.well-known/acme-challenge/ { root ${ACME_WEBROOT}; default_type text/plain; }"
      echo "    location / { return 301 https://\$host\$request_uri; }"
      echo "}"
      echo "server {"
      echo "    listen 443 ssl http2;"
      echo "    server_name ${domain};"
      echo "    ssl_certificate ${cert};"
      echo "    ssl_certificate_key ${key};"
    else
      echo "server {"
      echo "    listen 80;"
      echo "    server_name ${domain};"
      echo "    location ^~ /.well-known/acme-challenge/ { root ${ACME_WEBROOT}; default_type text/plain; }"
    fi
    echo "    client_max_body_size 64m;"
    echo "    location / {"
    echo "        proxy_pass http://kernpad_${SERVICE};"
    echo "        proxy_http_version 1.1;"
    echo "        proxy_set_header Host \$host;"
    echo "        proxy_set_header X-Real-IP \$remote_addr;"
    echo "        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;"
    echo "        proxy_set_header X-Forwarded-Proto \$scheme;"
    echo "        proxy_set_header Upgrade \$http_upgrade;"
    echo "        proxy_set_header Connection \"upgrade\";"
    echo "        proxy_read_timeout 300s;"
    echo "        proxy_buffering off;"
    echo "    }"
    echo "}"
  } > "$file"
  chmod 644 "$file" 2>/dev/null || true
}

apply_nginx_proxy_file() {
  local src="$1" panel="${PANEL,,}" confdir="" dst="" nginx_bin="" had_bak=0
  if [[ -n "$panel" ]]; then
    case "$panel" in bt|1panel) ;; *) die "未知面板类型：$PANEL（可选 bt / 1panel）" ;; esac
    confdir="$PANEL_CONF_DIR"
    if [[ -z "$confdir" ]]; then
      if [[ "$panel" == "bt" ]]; then
        confdir="/www/server/panel/vhost/nginx"
      else
        confdir="$(find /opt/1panel/apps -maxdepth 8 -type d \( -name conf.d -o -name vhost \) 2>/dev/null | head -1 || true)"
      fi
    fi
    [[ -n "$confdir" && -d "$confdir" ]] || die "未找到 ${PANEL} Nginx 配置目录，请通过 --panel-conf-dir 指定。"
    dst="${confdir}/${SERVICE}.conf"
  else
    if [[ ! -d /etc/nginx/conf.d ]]; then
      warn "未检测到 /etc/nginx/conf.d，已生成代理片段：$src"
      return 0
    fi
    dst="/etc/nginx/conf.d/${SERVICE}.conf"
  fi
  mkdir -p "$(dirname "$dst")" || die "无法创建 Nginx 配置目录：$(dirname "$dst")"
  local bak="${dst}.bak.$$"
  if [[ -f "$dst" ]]; then cp -a "$dst" "$bak" || die "备份现有 Nginx 配置失败：$dst"; had_bak=1; fi
  if ! cp "$src" "$dst"; then
    [[ "$had_bak" -eq 1 ]] && mv -f "$bak" "$dst" || true
    die "复制 Nginx 配置失败：$dst"
  fi
  local c
  for c in nginx openresty /www/server/nginx/sbin/nginx /opt/1panel/apps/openresty/openresty/bin/openresty; do
    if command -v "$c" >/dev/null 2>&1; then nginx_bin="$c"; break; fi
  done
  if [[ -n "$nginx_bin" ]] && ! "$nginx_bin" -t >/dev/null 2>&1; then
    if [[ "$had_bak" -eq 1 ]]; then mv -f "$bak" "$dst"; else rm -f "$dst"; fi
    die "Nginx 配置测试失败，已恢复原配置：$dst"
  fi
  [[ -n "$nginx_bin" ]] || warn "未找到 nginx / openresty 命令，跳过配置测试。"
  local reloaded=0 unit="nginx"
  [[ "$panel" == "1panel" ]] && unit="openresty"
  if [[ -n "$PANEL_RELOAD_CMD" ]]; then
    bash -c "$PANEL_RELOAD_CMD" >/dev/null 2>&1 && reloaded=1 || true
  elif command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "$unit" 2>/dev/null && systemctl reload "$unit" >/dev/null 2>&1; then
    reloaded=1
  elif [[ -n "$nginx_bin" ]] && "$nginx_bin" -s reload >/dev/null 2>&1; then
    reloaded=1
  fi
  [[ "$had_bak" -eq 1 ]] && rm -f "$bak"
  if [[ "$reloaded" -eq 1 ]]; then
    PROXY_APPLIED=1
    ok "已应用并重载 Nginx 配置：$dst"
  else
    warn "Nginx 配置已写入 $dst，但重载失败，请手动执行 nginx -t && systemctl reload ${unit}。"
  fi
}

obtain_acme_certificate() {
  local domain="${1:-${ACME_DOMAIN:-${PROXY_DOMAIN:-}}}"
  [[ -n "$domain" && "$domain" != "_" ]] || die "自动申请证书需要 --acme-domain 或 --proxy-domain。"
  [[ "$domain" =~ ^[A-Za-z0-9.-]+$ ]] || die "ACME 域名格式不合法：$domain（不支持通配符 / 路径）"
  [[ "$(id -u)" -eq 0 ]] || die "申请 HTTPS 证书需要 root 权限。"
  local email="${ACME_EMAIL:-admin@$domain}"
  mkdir -p "$ACME_WEBROOT" || die "无法创建 ACME webroot：$ACME_WEBROOT"
  local client=""
  if command -v certbot >/dev/null 2>&1; then
    client="certbot"
  elif command -v acme.sh >/dev/null 2>&1; then
    client="acme.sh"
  else
    say "未检测到 ACME 客户端，尝试自动安装 certbot…"
    if command -v apt-get >/dev/null 2>&1; then
      apt-get update -qq >/dev/null 2>&1 || true
      DEBIAN_FRONTEND=noninteractive apt-get install -y -qq certbot >/dev/null 2>&1 || true
    elif command -v dnf >/dev/null 2>&1; then
      dnf install -y -q certbot >/dev/null 2>&1 || true
    elif command -v yum >/dev/null 2>&1; then
      yum install -y -q certbot >/dev/null 2>&1 || true
    fi
    if command -v certbot >/dev/null 2>&1; then
      client="certbot"
    elif command -v acme.sh >/dev/null 2>&1; then
      client="acme.sh"
    else
      die "未找到 certbot 或 acme.sh，自动安装失败。请先安装 certbot（apt install certbot）或 acme.sh 后重试。"
    fi
  fi
  local cert="" key=""
  local reload_unit="nginx"
  [[ "${PANEL,,}" == "1panel" ]] && reload_unit="openresty"
  if [[ "$client" == "certbot" ]]; then
    local -a cargs=(certonly --webroot -w "$ACME_WEBROOT" -d "$domain" -m "$email" --agree-tos --non-interactive --keep-until-expiring)
    [[ "$ACME_STAGING" -eq 1 ]] && cargs+=(--staging)
    say "使用 Let's Encrypt (certbot) 申请证书：$domain"
    certbot "${cargs[@]}" || die "certbot 申请证书失败，请检查域名解析、80 端口与 webroot：$ACME_WEBROOT"
    cert="/etc/letsencrypt/live/${domain}/fullchain.pem"
    key="/etc/letsencrypt/live/${domain}/privkey.pem"
    [[ -s "$cert" && -s "$key" ]] || die "证书文件未生成：$cert"
    local cb
    cb="$(command -v certbot)"
    local renew_svc="/etc/systemd/system/${SERVICE}-cert-renew.service"
    local renew_timer="/etc/systemd/system/${SERVICE}-cert-renew.timer"
    cat > "$renew_svc" <<EOF
[Unit]
Description=Kernpad certificate renewal (${SERVICE})
After=network-online.target

[Service]
Type=oneshot
ExecStart=${cb} renew --quiet --deploy-hook "systemctl reload ${reload_unit} >/dev/null 2>&1 || true"
EOF
    cat > "$renew_timer" <<EOF
[Unit]
Description=Kernpad certificate renewal timer (${SERVICE})

[Timer]
OnCalendar=*-*-* 03,15:17:00
Persistent=true
RandomizedDelaySec=600
Unit=${SERVICE}-cert-renew.service

[Install]
WantedBy=timers.target
EOF
    chmod 644 "$renew_svc" "$renew_timer"
    systemctl daemon-reload >/dev/null 2>&1 || true
    if systemctl enable --now "${SERVICE}-cert-renew.timer" >/dev/null 2>&1; then
      ok "已启用自动续期：${SERVICE}-cert-renew.timer"
    else
      warn "已写入续期单元，但启用失败：${SERVICE}-cert-renew.timer"
    fi
  else
    local acme_bin home
    acme_bin="$(command -v acme.sh)"
    home="${HOME:-/root}/.acme.sh"
    mkdir -p "$home"
    local -a aargs=(--home "$home" --issue -d "$domain" -w "$ACME_WEBROOT")
    [[ "$ACME_STAGING" -eq 1 ]] && aargs+=(--staging)
    say "使用 acme.sh 申请证书：$domain"
    "$acme_bin" "${aargs[@]}" || die "acme.sh 申请证书失败，请检查域名解析、80 端口与 webroot：$ACME_WEBROOT"
    mkdir -p "/etc/kernpad/certs/${domain}"
    cert="/etc/kernpad/certs/${domain}/fullchain.pem"
    key="/etc/kernpad/certs/${domain}/privkey.pem"
    "$acme_bin" --home "$home" --install-cert -d "$domain" --fullchain-file "$cert" --key-file "$key" --reloadcmd "systemctl reload ${reload_unit} >/dev/null 2>&1 || true" \
      || die "acme.sh 安装证书失败：$domain"
    [[ -s "$cert" && -s "$key" ]] || die "证书文件未生成：$cert"
    ok "acme.sh 已配置自动续期（其自带 cron）"
  fi
  SSL_CERT="$cert"
  SSL_KEY="$key"
  if [[ -z "$PROXY_DOMAIN" || "$PROXY_DOMAIN" == "_" ]]; then PROXY_DOMAIN="$domain"; fi
  if [[ -z "$BASE_URL" ]]; then BASE_URL="https://$domain"; fi
  ok "HTTPS 证书已就绪：$SSL_CERT"
}

cmd_cert() {
  init_paths
  detect_existing
  detect_port
  local domain="${ACME_DOMAIN:-${PROXY_DOMAIN:-}}"
  [[ -n "$domain" ]] || die "请使用 --acme-domain 或 --proxy-domain 指定证书域名。"
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 为 $domain 申请 / 续期 HTTPS 证书（webroot: $ACME_WEBROOT$([[ "$ACME_STAGING" -eq 1 ]] && echo '，staging')）"
    echo "[plan] 将自动配置续期定时器（certbot）或使用 acme.sh 自带定时任务，并更新 Nginx HTTPS 配置。"
    return 0
  fi
  require_root
  obtain_acme_certificate "$domain"
  PROXY_MODE_ACME=1
  write_proxy_config
  save_install_conf
  write_state_info
}

write_proxy_config() {
  local acme_domain="${ACME_DOMAIN:-}" panel="${PANEL,,}"
  local domain="${PROXY_DOMAIN:-${acme_domain}}"
  if [[ -z "$domain" && "$APPLY_PROXY" -eq 0 && -z "$panel" && -z "$acme_domain" ]]; then
    return 0
  fi
  [[ -n "$domain" ]] || domain="_"
  local type="${PROXY_TYPE,,}" port="${PORT:-8080}"
  case "$type" in nginx|caddy) ;; *) die "不支持的反向代理类型：$PROXY_TYPE（可选 nginx / caddy）" ;; esac
  if [[ "$domain" != "_" && ! "$domain" =~ ^[A-Za-z0-9*._-]+$ ]]; then die "反向代理域名格式不合法：$domain"; fi
  if [[ -n "$SSL_CERT" || -n "$SSL_KEY" ]]; then
    [[ -n "$SSL_CERT" && -n "$SSL_KEY" ]] || die "启用 HTTPS 需要同时提供 --ssl-cert 与 --ssl-key。"
    [[ -r "$SSL_CERT" ]] || die "无法读取 SSL 证书：$SSL_CERT"
    [[ -r "$SSL_KEY" ]] || die "无法读取 SSL 私钥：$SSL_KEY"
    [[ "$type" == "nginx" ]] || warn "Caddy 会自动申请证书，--ssl-cert/--ssl-key 仅用于 Nginx 配置。"
  fi
  if [[ -n "$panel" ]]; then
    case "$panel" in bt|1panel) ;; *) die "未知面板类型：$PANEL（可选 bt / 1panel）" ;; esac
    [[ "$type" == "nginx" ]] || die "宝塔 / 1Panel 一键配置仅支持 Nginx 反向代理（当前：$PROXY_TYPE）。"
  fi
  if [[ "$type" == "caddy" && -n "$acme_domain" && -z "$SSL_CERT" ]]; then
    warn "Caddy 会自动申请与续期 HTTPS 证书，本次忽略 --acme-* 参数。"
  fi
  PROXY_FILE="$APP_DIR/proxy-${type}-${SERVICE}.conf"
  mkdir -p "$APP_DIR"
  if [[ "$type" == "nginx" ]]; then
    if [[ -n "$acme_domain" && -z "$SSL_CERT" && -z "${PROXY_MODE_ACME:-}" ]]; then
      domain="$acme_domain"
      PROXY_DOMAIN="${PROXY_DOMAIN:-$domain}"
      render_nginx_proxy_file "$PROXY_FILE" "$domain" "$port" "" ""
      apply_nginx_proxy_file "$PROXY_FILE"
      obtain_acme_certificate "$domain"
      render_nginx_proxy_file "$PROXY_FILE" "$domain" "$port" "$SSL_CERT" "$SSL_KEY"
      apply_nginx_proxy_file "$PROXY_FILE"
      ok "已生成 HTTPS 反向代理配置：$PROXY_FILE"
      return 0
    fi
    render_nginx_proxy_file "$PROXY_FILE" "$domain" "$port" "$SSL_CERT" "$SSL_KEY"
    chmod 644 "$PROXY_FILE" 2>/dev/null || true
    ok "已生成反向代理配置片段：$PROXY_FILE"
    if [[ "$APPLY_PROXY" -eq 1 || -n "$panel" || -n "${PROXY_MODE_ACME:-}" ]]; then
      apply_nginx_proxy_file "$PROXY_FILE"
    fi
    if [[ "$panel" == "bt" ]]; then
      ok "宝塔面板：已将站点配置写入 ${PANEL_CONF_DIR:-/www/server/panel/vhost/nginx}/${SERVICE}.conf 并重载 Nginx。"
    elif [[ "$panel" == "1panel" ]]; then
      ok "1Panel：已写入 Nginx 配置目录并重载 OpenResty/Nginx。"
    fi
  else
    {
      echo "# Kernpad Caddy 反向代理片段（install.sh 生成，可放入 Caddyfile）"
      echo "${domain} {"
      echo "    encode zstd gzip"
      echo "    request_body {"
      echo "        max_size 64MB"
      echo "    }"
      echo "    reverse_proxy 127.0.0.1:${port}"
      echo "}"
    } > "$PROXY_FILE"
    chmod 644 "$PROXY_FILE" 2>/dev/null || true
    ok "已生成反向代理配置片段：$PROXY_FILE"
    if [[ "$APPLY_PROXY" -eq 1 ]]; then
      warn "仅 Nginx 支持自动应用；Caddy 片段已生成，请按需加入 Caddyfile 后 reload。"
    fi
  fi
}

zero_downtime_upgrade() {
  local old_bin="$BIN" backup_bin="${BACKUP_DIR:-}/kernpad" cand="${SERVICE}-canary-$$"
  local want_ver="${NEW_VERSION##* }"
  command -v systemd-run >/dev/null 2>&1 || return 2
  grep -q -- '-reuseport' "$UNIT" 2>/dev/null || return 2
  say "启动候选实例进行零停机升级健康验证…"
  if ! systemd-run --unit="$cand" --description="Kernpad canary (${SERVICE})" \
      --property=User="$SERVICE_USER" --property=Group="$SERVICE_USER" --property=WorkingDirectory="$APP_DIR" \
      --property=Environment="KERNPAD_DATA_DIR=$DATA_DIR" --property=Environment="KERNPAD_ADDR=127.0.0.1:$PORT" \
      --property=Environment="KERNPAD_CONFIG=$CONFIG" --collect \
      "$BIN" -addr "127.0.0.1:${PORT}" -config "$CONFIG" -reuseport >/dev/null 2>&1; then
    warn "候选实例启动失败，旧服务保持运行。"
    rm -f "${DATA_DIR}/update.pending" 2>/dev/null || true
    if [[ -f "$backup_bin" ]]; then
      cp -f "$backup_bin" "$old_bin" 2>/dev/null || true
      chmod 755 "$old_bin" 2>/dev/null || true
      chown "$SERVICE_USER:$SERVICE_USER" "$old_bin" 2>/dev/null || true
    fi
    return 1
  fi
  local ready=0 i h=""
  for i in $(seq 1 30); do
    sleep 0.5
    systemctl is-active --quiet "$cand" 2>/dev/null || continue
    h="$(print_health 2>/dev/null || true)"
    if printf '%s' "$h" | grep -q "\"version\"[[:space:]]*:[[:space:]]*\"${want_ver}\""; then ready=1; break; fi
  done
  if [[ "$ready" -ne 1 ]]; then
    warn "候选实例未通过新版本健康检查，保持旧服务运行。"
    rm -f "${DATA_DIR}/update.pending" 2>/dev/null || true
    systemctl stop "$cand" >/dev/null 2>&1 || true
    if [[ -f "$backup_bin" ]]; then
      cp -f "$backup_bin" "$old_bin" 2>/dev/null || true
      chown "$SERVICE_USER:$SERVICE_USER" "$old_bin" 2>/dev/null || true
    fi
    return 1
  fi
  say "候选实例健康，切换 systemd 服务…"
  systemctl stop "$SERVICE" >/dev/null 2>&1 || true
  if ! systemctl start "$SERVICE" >/dev/null 2>&1; then
    warn "新版本 systemd 启动失败，正在恢复旧版本…"
    rm -f "${DATA_DIR}/update.pending" 2>/dev/null || true
    systemctl stop "$cand" >/dev/null 2>&1 || true
    if [[ -f "$backup_bin" ]]; then cp -f "$backup_bin" "$old_bin"; chmod 755 "$old_bin"; chown "$SERVICE_USER:$SERVICE_USER" "$old_bin" 2>/dev/null || true; fi
    systemctl start "$SERVICE" >/dev/null 2>&1 || true
    return 1
  fi
  sleep 1
  if ! health_check_deep; then
    warn "新服务健康检查失败，恢复旧版本…"
    rm -f "${DATA_DIR}/update.pending" 2>/dev/null || true
    systemctl stop "$cand" >/dev/null 2>&1 || true
    systemctl stop "$SERVICE" >/dev/null 2>&1 || true
    if [[ -f "$backup_bin" ]]; then cp -f "$backup_bin" "$old_bin"; chmod 755 "$old_bin"; chown "$SERVICE_USER:$SERVICE_USER" "$old_bin" 2>/dev/null || true; fi
    systemctl start "$SERVICE" >/dev/null 2>&1 || true
    return 1
  fi
  systemctl stop "$cand" >/dev/null 2>&1 || true
  ok "零停机升级完成：请求通过 SO_REUSEPORT 在两个实例间平滑交接。"
  return 0
}

write_logrotate() {
  [[ -d /etc/logrotate.d ]] || return 0
  local f="/etc/logrotate.d/${SERVICE}"
  {
    echo "# Kernpad 日志轮转（install.sh 生成）"
    echo "${AUDIT_LOG} ${APP_DIR}/logs/*.log {"
    echo "    weekly"
    echo "    rotate 8"
    echo "    missingok"
    echo "    notifempty"
    echo "    compress"
    echo "    copytruncate"
    echo "}"
  } > "$f"
  chmod 644 "$f" 2>/dev/null || true
  ok "已写入日志轮转配置：$f"
}

write_backup_timer() {
  [[ -n "$BACKUP_SCHEDULE" ]] || return 0
  local oncal="" s="$BACKUP_SCHEDULE"
  case "${s,,}" in
    hourly) oncal="hourly" ;;
    daily) oncal="daily" ;;
    [0-2][0-9]:[0-5][0-9]) oncal="*-*-* ${s}:00" ;;
    *) oncal="$s" ;;
  esac
  local svc="kernpad-backup-${SERVICE}"
  local unit="/etc/systemd/system/${svc}.service" timer="/etc/systemd/system/${svc}.timer"
  if [[ ! -f "$APP_DIR/install.sh" ]]; then
    warn "应用目录缺少 install.sh，无法创建定时备份（可通过 install 重新部署以复制脚本）。"
    return 0
  fi
  cat > "$unit" <<EOF
[Unit]
Description=Kernpad scheduled backup (${SERVICE})
After=network.target

[Service]
Type=oneshot
ExecStart=/bin/bash ${APP_DIR}/install.sh backup --yes --app-dir ${APP_DIR} --service ${SERVICE} --keep-backups ${KEEP_BACKUPS}
EOF
  cat > "$timer" <<EOF
[Unit]
Description=Kernpad scheduled backup timer (${SERVICE})

[Timer]
OnCalendar=${oncal}
Persistent=true
RandomizedDelaySec=120
Unit=${svc}.service

[Install]
WantedBy=timers.target
EOF
  chmod 644 "$unit" "$timer"
  systemctl daemon-reload
  if systemctl enable --now "${svc}.timer" >/dev/null 2>&1; then
    ok "已启用定时备份：${svc}.timer（${oncal}）"
  else
    warn "定时备份器已写入，但启用失败：${svc}.timer"
  fi
}

save_install_conf() {
  local f="$APP_DIR/install.conf"
  {
    printf '# Kernpad 安装配置（install.sh save；命令行参数优先级更高）\n'
    printf 'APP_DIR=%q\n' "$APP_DIR"
    printf 'SERVICE=%q\n' "$SERVICE"
    printf 'PORT=%q\n' "$PORT"
    printf 'DATA_DIR=%q\n' "$DATA_DIR"
    printf 'BASE_URL=%q\n' "${BASE_URL:-}"
    printf 'DRIVER=%q\n' "$(current_driver)"
    printf 'KEEP_BACKUPS=%q\n' "$KEEP_BACKUPS"
    printf 'AUTO_ROLLBACK=%q\n' "$AUTO_ROLLBACK"
    printf 'PROXY_DOMAIN=%q\n' "${PROXY_DOMAIN:-}"
    printf 'PROXY_TYPE=%q\n' "${PROXY_TYPE:-nginx}"
    printf 'SSL_CERT=%q\n' "${SSL_CERT:-}"
    printf 'SSL_KEY=%q\n' "${SSL_KEY:-}"
    printf 'ACME_DOMAIN=%q\n' "${ACME_DOMAIN:-}"
    printf 'ACME_EMAIL=%q\n' "${ACME_EMAIL:-}"
    printf 'ACME_WEBROOT=%q\n' "${ACME_WEBROOT:-/var/www/html}"
    printf 'PANEL=%q\n' "${PANEL:-}"
    printf 'PANEL_DOMAIN=%q\n' "${PANEL_DOMAIN:-}"
    printf 'PANEL_CONF_DIR=%q\n' "${PANEL_CONF_DIR:-}"
    printf 'PANEL_RELOAD_CMD=%q\n' "${PANEL_RELOAD_CMD:-}"
    printf 'ZERO_DOWNTIME=%q\n' "$ZERO_DOWNTIME"
    printf 'BACKUP_REMOTE=%q\n' "${BACKUP_REMOTE:-}"
    if [[ -n "${BACKUP_SCHEDULE:-}" ]]; then
      printf 'BACKUP_SCHEDULE=%q\n' "$BACKUP_SCHEDULE"
    else
      printf 'BACKUP_SCHEDULE=""\n'
    fi
  } > "$f"
  chmod 600 "$f" 2>/dev/null || true
  ok "已保存安装配置：$f（不含数据库密码）"
}

write_state_info() {
  local f="$APP_DIR/install-state.json"
  local active="false"
  systemctl is-active --quiet "$SERVICE" 2>/dev/null && active="true"
  {
    printf '{\n'
    printf '  "installer_version": "%s",\n' "$(json_escape "$INSTALLER_VERSION")"
    printf '  "version": "%s",\n' "$(json_escape "$(current_version "$BIN")")"
    printf '  "service": "%s",\n' "$(json_escape "$SERVICE")"
    printf '  "app_dir": "%s",\n' "$(json_escape "$APP_DIR")"
    printf '  "data_dir": "%s",\n' "$(json_escape "$DATA_DIR")"
    printf '  "port": %s,\n' "${PORT:-0}"
    printf '  "driver": "%s",\n' "$(json_escape "$(current_driver)")"
    printf '  "active": %s,\n' "$active"
    printf '  "proxy_file": "%s",\n' "$(json_escape "${PROXY_FILE:-}")"
    printf '  "backup_schedule": "%s",\n' "$(json_escape "${BACKUP_SCHEDULE:-}")"
    printf '  "acme_domain": "%s",\n' "$(json_escape "${ACME_DOMAIN:-}")"
    printf '  "panel": "%s",\n' "$(json_escape "${PANEL:-}")"
    printf '  "zero_downtime": %s,\n' "$( [[ "$ZERO_DOWNTIME" -eq 1 ]] && echo true || echo false )"
    printf '  "updated_at": "%s"\n' "$(date -Is)"
    printf '}\n'
  } > "$f"
  chmod 600 "$f" 2>/dev/null || true
}

# ------------------------- 安装 / 升级 -------------------------
do_install() {
  init_paths
  detect_existing
  detect_port
  local previous_version="$( [[ -f "$BIN" ]] && current_version "$BIN" || echo "无" )"

  if [[ "$EXISTING" -eq 0 ]]; then
    say "未检测到已有安装，开始全新安装。"
    configure_database
    if [[ "$INTERACTIVE" -eq 1 && -z "$BASE_URL" ]]; then
      local bu=""
      read -r -p "站点访问地址（如 https://blog.example.com，可留空稍后设置）：" bu || true
      BASE_URL="$bu"
    fi
  else
    say "检测到已有安装（版本：$previous_version，应用目录：$APP_DIR，端口：$PORT）"
    if [[ "$DRIVER_SET" -eq 1 || -n "$DSN" || -n "$DB_HOST" || -n "$DB_PORT" || -n "$DB_NAME" || -n "$DB_USER" || -n "$DB_PASS" ]]; then
      warn "已有安装的升级会保留现有数据库配置（$CONFIG / systemd 环境），已忽略 --driver/--dsn/--db-* 参数。"
    fi
    if [[ -n "$BASE_URL" ]]; then
      warn "已有安装升级不会覆盖现有配置，已忽略 --base-url。"
    fi
  fi

  resolve_binary
  preflight

  local zd_mode=0
  if [[ "$EXISTING" -eq 1 && "$ZERO_DOWNTIME" -eq 1 ]]; then
    if systemctl is-active --quiet "$SERVICE" 2>/dev/null && grep -q -- '-reuseport' "$UNIT" 2>/dev/null && command -v systemd-run >/dev/null 2>&1; then
      zd_mode=1
    else
      warn "当前安装未满足零停机条件（需运行中、unit 已启用 -reuseport 且存在 systemd-run），本次将采用短暂重启升级。"
    fi
  fi

  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] Kernpad 安装计划预演（不会修改系统）"
    echo "  操作：$( [[ "$EXISTING" -eq 1 ]] && echo '升级/重部署' || echo '全新安装' )"
    echo "  应用目录：$APP_DIR   服务：$SERVICE   端口：$PORT"
    echo "  当前版本：$previous_version   目标版本：$NEW_VERSION"
    echo "  数据目录：$DATA_DIR   数据库：$( [[ "$EXISTING" -eq 1 ]] && current_driver || echo "${DRIVER:-sqlite}" )"
    echo "  升级前备份：$( [[ "$EXISTING" -eq 1 ]] && echo '是' || echo '否（全新安装）' )"
    [[ -n "$PROXY_DOMAIN" ]] && echo "  反向代理：$PROXY_TYPE / $PROXY_DOMAIN → http://127.0.0.1:$PORT"
    [[ -n "$ACME_DOMAIN" ]] && echo "  HTTPS 证书：自动申请 $ACME_DOMAIN（webroot $ACME_WEBROOT）"
    [[ -n "$PANEL" ]] && echo "  面板自动配置：$PANEL → ${PANEL_CONF_DIR:-自动检测}"
    if [[ "$EXISTING" -eq 1 && "$ZERO_DOWNTIME" -eq 1 ]]; then
      echo "  零停机升级：$([[ "$zd_mode" -eq 1 ]] && echo 'SO_REUSEPORT 候选实例验证后切换' || echo '条件不足，短暂重启')"
    fi
    [[ -n "$BACKUP_SCHEDULE" ]] && echo "  定时备份：$BACKUP_SCHEDULE"
    [[ -n "$BACKUP_REMOTE" ]] && echo "  远端备份：$BACKUP_REMOTE"
    echo "  将写入：二进制、配置、systemd 服务（首次安装）、安装配置 install.conf、状态清单 install-state.json"
    exit 0
  fi

  if [[ "$EXISTING" -eq 1 ]]; then
    if [[ "$zd_mode" -eq 0 ]] && systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
      say "停止 $SERVICE 服务以创建一致性备份…"
      systemctl stop "$SERVICE"
      SERVICE_WAS_STOPPED=1
    fi
    if ! create_backup; then
      warn "备份失败，正在恢复启动原服务…"
      systemctl start "$SERVICE" >/dev/null 2>&1 || true
      SERVICE_WAS_STOPPED=0
      die "升级前备份失败，已中止升级（原有文件未被修改）。请检查磁盘空间或使用 --no-data-backup 重试。"
    fi
  fi

  ensure_user_dirs
  install_binary

  if [[ "$EXISTING" -eq 0 ]]; then
    write_config
    write_unit
  elif [[ ! -f "$UNIT" ]]; then
    say "缺少 systemd 服务文件，重新生成：$UNIT"
    write_unit
  elif ! grep -q -- '-reuseport' "$UNIT" 2>/dev/null; then
    say "升级 systemd 服务配置以启用零停机能力（-reuseport）…"
    write_unit
  else
    say "保留现有 systemd 服务配置：$UNIT"
  fi
  chown "$SERVICE_USER:$SERVICE_USER" "$BIN" "$CONFIG" 2>/dev/null || true
  chmod 600 "$CONFIG" 2>/dev/null || true

  systemctl daemon-reload
  systemctl enable "$SERVICE" >/dev/null 2>&1 || warn "systemctl enable $SERVICE 失败（可手动执行）"
  say "启动服务 $SERVICE…"
  if [[ "$zd_mode" -eq 1 ]]; then
    local zd_rc=0
    zero_downtime_upgrade || zd_rc=$?
    if [[ "$zd_rc" -eq 2 ]]; then
      warn "零停机条件不足，回退为短暂重启升级。"
      systemctl restart "$SERVICE"
    elif [[ "$zd_rc" -ne 0 ]]; then
      warn "零停机升级失败，旧版本已保持/恢复运行。"
      audit "result=zero-downtime-failed"
      exit 5
    fi
  else
    systemctl restart "$SERVICE"
  fi
  SERVICE_WAS_STOPPED=0

  if health_check_deep; then
    ok "健康检查通过：/healthz、首页与 /admin 均正常"
  else
    warn "健康检查失败，最近日志："
    journalctl -u "$SERVICE" -n 40 --no-pager 2>/dev/null || true
    systemctl status "$SERVICE" --no-pager 2>/dev/null || true
    if [[ "$EXISTING" -eq 1 && -n "$BACKUP_DIR" && "$AUTO_ROLLBACK" -eq 1 ]]; then
      warn "升级后健康检查失败，正在自动回滚到备份：$BACKUP_DIR"
      audit "result=auto-rollback backup=$(basename "$BACKUP_DIR")"
      local saved_arg1="$ARG1" saved_yes="$ASSUME_YES"
      ARG1="$BACKUP_DIR"
      ASSUME_YES=1
      if cmd_rollback; then
        warn "已自动回滚到升级前版本，请检查上面的日志与回滚结果。"
      else
        warn "自动回滚失败，请手动执行：bash $0 rollback --yes"
      fi
      ARG1="$saved_arg1"
      ASSUME_YES="$saved_yes"
      exit 5
    elif [[ -n "$BACKUP_DIR" ]]; then
      warn "可使用下面的命令回滚到升级前版本："
      echo "    bash $0 rollback --yes"
    fi
    exit 5
  fi

  # 部署辅助产物：脚本副本、配置、状态清单、反向代理片段、日志轮转、定时备份
  if [[ -f "$SCRIPT_DIR/install.sh" ]]; then
    install -m 0755 "$SCRIPT_DIR/install.sh" "$APP_DIR/install.sh" 2>/dev/null || true
  fi
  save_install_conf
  write_state_info
  write_proxy_config
  write_logrotate
  write_backup_timer

  echo
  if [[ "$EXISTING" -eq 0 ]]; then
    ok "Kernpad 全新安装完成"
  else
    ok "Kernpad 升级/重部署完成：$previous_version → $(current_version "$BIN")"
    [[ -n "$BACKUP_DIR" ]] && echo "    备份目录：$BACKUP_DIR"
    echo "    回滚命令：bash $0 rollback --yes"
  fi
  echo "    应用目录：$APP_DIR"
  echo "    程序路径：$BIN（$(current_version "$BIN")）"
  echo "    数据目录：$DATA_DIR"
  echo "    监听地址：http://127.0.0.1:${PORT}"
  echo "    数据库类型：$(current_driver)"
  echo "    健康检查：$(print_health || true)"
  echo "    安装配置：$APP_DIR/install.conf"
  echo "    安装脚本副本：$APP_DIR/install.sh"
  [[ -n "${PROXY_FILE:-}" ]] && echo "    反代配置片段：$PROXY_FILE"
  [[ -n "$BACKUP_SCHEDULE" ]] && echo "    定时备份：已启用（$BACKUP_SCHEDULE）"
  echo
  echo "下一步："
  if [[ -n "$PANEL" ]]; then
    echo "  1) 已自动写入 ${PANEL} 的 Nginx 站点配置：${PROXY_FILE}（或将服务指向已经生效的 HTTPS 反代）"
  else
    echo "  1) 在宝塔 / 1Panel 中创建网站或反向代理，指向 http://127.0.0.1:${PORT}"
    echo "     也可使用 --panel bt|1panel --panel-domain 域名 --acme-domain 域名 全自动配置"
  fi
  echo "  2) 浏览器首次访问会进入 /install 安装向导，创建管理员账号。"
  echo "  3) 常用命令：bash $0 status | logs | backups | rollback | uninstall"
}

# ------------------------- 查看状态 / 日志 / 备份 -------------------------
cmd_status() {
  init_paths
  detect_existing
  detect_port
  local active="inactive" active_json="false" ver driver base_url="" h=""
  local bsched="$BACKUP_SCHEDULE" pfile=""
  if [[ -z "$bsched" && -f "$APP_DIR/install.conf" ]]; then
    bsched="$(sed -nE 's/^BACKUP_SCHEDULE="?([^"]*)"?$/\1/p' "$APP_DIR/install.conf" | tail -1 || true)"
  fi
  pfile="$(ls "$APP_DIR"/proxy-*-"$SERVICE".conf 2>/dev/null | head -1 || true)"
  if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
    active="active"; active_json="true"
  fi
  ver="$(current_version "$BIN")"
  driver="$(current_driver)"
  if [[ -f "$CONFIG" ]]; then
    base_url="$(sed -nE 's/^[[:space:]]*base_url[[:space:]]*=[[:space:]]*"([^"]+)".*/\1/p' "$CONFIG" | tail -1 || true)"
  fi
  if command -v curl >/dev/null 2>&1 || command -v wget >/dev/null 2>&1; then
    h="$(print_health 2>/dev/null || true)"
  fi
  if [[ "$JSON_OUTPUT" -eq 1 ]]; then
    printf '{\n'
    printf '  "installer_version": "%s",\n' "$(json_escape "$INSTALLER_VERSION")"
    printf '  "service": "%s",\n' "$(json_escape "$SERVICE")"
    printf '  "app_dir": "%s",\n' "$(json_escape "$APP_DIR")"
    printf '  "bin": "%s",\n' "$(json_escape "$BIN")"
    printf '  "config": "%s",\n' "$(json_escape "$CONFIG")"
    printf '  "data_dir": "%s",\n' "$(json_escape "$DATA_DIR")"
    printf '  "unit": "%s",\n' "$(json_escape "$UNIT")"
    printf '  "active": %s,\n' "$active_json"
    printf '  "version": "%s",\n' "$(json_escape "$ver")"
    printf '  "driver": "%s",\n' "$(json_escape "$driver")"
    printf '  "port": %s,\n' "${PORT:-0}"
    printf '  "base_url": "%s",\n' "$(json_escape "$base_url")"
    printf '  "health_ok": %s,\n' "$( [[ -n "$h" ]] && echo true || echo false )"
    printf '  "health": "%s",\n' "$(json_escape "$h")"
    printf '  "backup_schedule": "%s"\n' "$(json_escape "$bsched")"
    printf '}\n'
    return 0
  fi
  echo "Kernpad 服务状态"
  echo "  安装脚本版本：$INSTALLER_VERSION"
  echo "  应用目录：$APP_DIR"
  echo "  程序路径：$BIN"
  echo "  配置文件：$CONFIG"
  echo "  数据目录：$DATA_DIR"
  echo "  systemd：$UNIT"
  if [[ "$active" == "active" ]]; then
    echo "  运行状态：运行中 (active)"
  else
    echo "  运行状态：未运行 (inactive)"
  fi
  echo "  程序版本：$ver"
  echo "  数据库类型：$driver"
  echo "  监听端口：$PORT"
  echo "  站点地址：${base_url:-未设置}"
  if [[ -n "$h" ]]; then
    echo "  健康检查：$h"
  else
    echo "  健康检查：失败（http://127.0.0.1:${PORT}/healthz 无响应）"
  fi
  [[ -n "$pfile" ]] && echo "  反代配置片段：$pfile"
  [[ -n "$bsched" ]] && echo "  定时备份：$bsched"
}

list_backups() {
  local dir="$APP_DIR/installer-backups"
  [[ -d "$dir" ]] || return 0
  local d
  for d in "$dir"/*; do
    [[ -d "$d" && -f "$d/manifest.env" ]] && basename "$d"
  done | sort -r
}

cmd_backups() {
  init_paths
  local name d
  local -a names=()
  while IFS= read -r name; do
    [[ -n "$name" ]] && names+=("$name")
  done < <(list_backups)
  if [[ ${#names[@]} -eq 0 ]]; then
    if [[ "$JSON_OUTPUT" -eq 1 ]]; then
      echo "[]"
    else
      echo "还没有升级备份（备份目录：$APP_DIR/installer-backups）。"
    fi
    return 0
  fi
  if [[ "$JSON_OUTPUT" -eq 1 ]]; then
    local first=1
    printf '[\n'
    for name in "${names[@]}"; do
      d="$APP_DIR/installer-backups/$name"
      (
        # shellcheck disable=SC1091
        source "$d/manifest.env"
        [[ "$first" -eq 1 ]] || printf ',\n'
        printf '  {"name":"%s","old_version":"%s","has_data":%s,"has_db":%s,"driver":"%s","created_at":"%s","has_sums":%s}' \
          "$(json_escape "$name")" "$(json_escape "${OLD_VERSION:-}")" \
          "$( [[ "${HAS_DATA:-0}" == "1" ]] && echo true || echo false )" \
          "$( [[ "${HAS_DB:-0}" == "1" || -f "$d/db.sql.gz" ]] && echo true || echo false )" \
          "$(json_escape "${DB_DRIVER:-sqlite}")" "$(json_escape "${CREATED_AT:-}")" \
          "$( [[ -f "$d/SHA256SUMS" ]] && echo true || echo false )"
      )
      first=0
    done
    printf '\n]\n'
    return 0
  fi
  echo "可用备份（最新的在最上面）："
  for name in "${names[@]}"; do
    d="$APP_DIR/installer-backups/$name"
    (
      # shellcheck disable=SC1091
      source "$d/manifest.env"
      printf '  %-20s 旧版本=%-22s 数据备份=%s 数据库=%s 创建时间=%s\n' \
        "$name" "${OLD_VERSION:-未知}" \
        "$( [[ "${HAS_DATA:-0}" == "1" ]] && echo 有 || echo 无 )" \
        "${DB_DRIVER:-sqlite}" "${CREATED_AT:-?}"
      [[ -f "$d/db.sql.gz" ]] && printf '        数据库逻辑备份：db.sql.gz\n'
    )
  done
  echo "回滚到最新备份：bash $0 rollback --yes"
}

cmd_verify_backup() {
  init_paths
  local name="$ARG1" target=""
  if [[ -n "$name" && -f "$name/manifest.env" ]]; then
    target="$(cd "$name" && pwd)"
  elif [[ -n "$name" ]]; then
    target="$APP_DIR/installer-backups/$name"
  else
    name="$(list_backups | head -1 || true)"
    [[ -n "$name" ]] || die "没有可用于校验的备份。"
    target="$APP_DIR/installer-backups/$name"
  fi
  [[ -f "$target/manifest.env" ]] || die "找不到备份：$target"
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 将校验备份 $target 的 SHA256、tar 归档与数据库压缩包。"
    return 0
  fi
  verify_backup_dir "$target"
  (
    # shellcheck disable=SC1091
    source "$target/manifest.env"
    echo "备份：$(basename "$target")  旧版本=${OLD_VERSION:-未知}  创建=${CREATED_AT:-?}"
    echo "  数据备份=${HAS_DATA:-0}  数据库逻辑备份=$( [[ -f "$target/db.sql.gz" ]] && echo 有 || echo 无 )"
  )
  ok "备份校验完成：$target"
}

cmd_backup_only() {
  check_deps
  init_paths
  detect_existing
  detect_port
  [[ "$EXISTING" -eq 1 ]] || die "未检测到已安装的 Kernpad（$APP_DIR）。"
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 将为 $APP_DIR（$SERVICE，端口 $PORT）创建一次备份，并应用保留策略 ${KEEP_BACKUPS}。"
    [[ -n "$BACKUP_REMOTE" ]] && echo "[plan] 备份后同步到：$BACKUP_REMOTE"
    return 0
  fi
  create_backup
}

cmd_self_update() {
  check_deps
  local src="${ARG1:-}" target="$SCRIPT_DIR/install.sh" tmp=""
  if [[ -z "$src" ]]; then
    die "请提供新版 install.sh 的文件路径或 URL：bash install.sh self-update <文件|URL>"
  fi
  if [[ "$src" =~ ^https?:// ]]; then
    if [[ "$OFFLINE" -eq 1 ]]; then die "离线模式禁止下载：$src"; fi
    tmp="$(mktemp -d)"
    download_to "$src" "$tmp/install.sh.new" || die "下载安装脚本失败：$src"
    src="$tmp/install.sh.new"
  fi
  [[ -f "$src" ]] || die "找不到安装脚本：$src"
  if [[ "$(readlink -f "$src" 2>/dev/null || true)" == "$(readlink -f "$target" 2>/dev/null || true)" ]]; then
    die "待更新脚本与当前脚本是同一个文件：$src"
  fi
  if [[ -n "$EXPECTED_SHA256" ]]; then
    local expected actual
    expected="$(printf '%s' "$EXPECTED_SHA256" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
    actual="$(sha256sum "$src" | awk '{print $1}')"
    [[ "$actual" == "$expected" ]] || die "安装脚本 SHA-256 校验失败（期望 $expected，实际 $actual）"
    ok "安装脚本 SHA-256 校验通过"
  fi
  verify_signature "$src"
  head -1 "$src" | grep -q '^#!.*bash' || die "待更新文件不是 bash 脚本：$src"
  bash -n "$src" || die "安装脚本语法检查失败：$src"
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 将备份当前脚本 $(basename "$target") 为 install.sh.bak-<时间>，然后替换为 $src。"
    return 0
  fi
  local ts bak
  ts="$(date +%Y%m%d-%H%M%S)"
  [[ -f "$target" ]] && bak="${target}.bak-${ts}" && cp -a "$target" "$bak" && ok "已备份旧脚本：$bak"
  local newtmp="${target}.new.$$"
  cp -f "$src" "$newtmp"
  chmod 755 "$newtmp"
  mv -f "$newtmp" "$target"
  ok "安装脚本已更新：$target（installer ${INSTALLER_VERSION}）"
  if [[ -n "$tmp" ]]; then rm -rf "$tmp"; fi
  return 0
}

# ------------------------- doctor / list -------------------------
cmd_doctor() {
  init_paths
  detect_existing
  detect_port
  local -a levels=() names=() details=()
  report() {
    levels+=("$1"); names+=("$2"); details+=("$3")
    if [[ "$JSON_OUTPUT" -eq 0 ]]; then
      case "$1" in
        OK) printf '  [OK]   %s：%s\n' "$2" "$3" ;;
        WARN) printf '  [WARN] %s：%s\n' "$2" "$3" ;;
        *) printf '  [FAIL] %s：%s\n' "$2" "$3" ;;
      esac
    fi
  }
  local active="false" ver="未安装" driver="sqlite" port_state="unknown"
  command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "$SERVICE" 2>/dev/null && active="true"
  if [[ "$active" == "true" ]]; then report OK "服务" "$SERVICE 运行中"; else report FAIL "服务" "$SERVICE 未运行（systemctl status $SERVICE）"; fi
  if [[ -e "$UNIT" ]]; then report OK "systemd 单元" "$UNIT 存在"; else report WARN "systemd 单元" "未找到 $UNIT"; fi
  if [[ -f "$BIN" && -x "$BIN" ]]; then
    ver="$(current_version "$BIN")"
    report OK "程序" "$BIN（$ver）"
  else
    report FAIL "程序" "缺少或不可执行：$BIN"
  fi
  if [[ -f "$CONFIG" ]]; then
    local perms
    perms="$(stat -c %a "$CONFIG" 2>/dev/null || echo '?')"
    if [[ "$perms" == "600" || "$perms" == "400" ]]; then report OK "配置权限" "$CONFIG（$perms）"; else report WARN "配置权限" "$CONFIG 权限为 $perms，建议 chmod 600"; fi
  else
    report FAIL "配置" "缺少 $CONFIG"
  fi
  if command -v ss >/dev/null 2>&1; then
    if ss -ltn 2>/dev/null | awk '{print $4}' | grep -Eq "[:.]${PORT}$"; then port_state="listening"; else port_state="closed"; fi
  elif command -v lsof >/dev/null 2>&1; then
    lsof -nP -iTCP:"${PORT}" -sTCP:LISTEN >/dev/null 2>&1 && port_state="listening" || port_state="closed"
  fi
  if [[ "$port_state" == "listening" ]]; then report OK "端口" "127.0.0.1:${PORT} 正在监听"; elif [[ "$port_state" == "closed" ]]; then report FAIL "端口" "127.0.0.1:${PORT} 未监听"; else report WARN "端口" "缺少 ss/lsof，无法检查 ${PORT}"; fi
  local h=""
  h="$(print_health 2>/dev/null || true)"
  if [[ -n "$h" ]] && printf '%s' "$h" | grep -q '"status"[[:space:]]*:[[:space:]]*"ok"'; then
    report OK "健康接口" "/healthz 正常：$h"
  else
    report FAIL "健康接口" "/healthz 异常或无法访问"
  fi
  if http_ok "http://127.0.0.1:${PORT}/"; then report OK "首页" "http://127.0.0.1:${PORT}/ 可访问"; else report WARN "首页" "首页返回非 2xx/3xx"; fi
  if http_ok "http://127.0.0.1:${PORT}/admin/"; then report OK "后台" "http://127.0.0.1:${PORT}/admin/ 可访问"; else report WARN "后台" "后台返回非 2xx/3xx"; fi
  driver="$(current_driver)"
  if [[ "$driver" == "sqlite" ]]; then
    local dbpath=""
    dbpath="$(sqlite_db_file)"
    if [[ -n "$dbpath" ]]; then
      if command -v sqlite3 >/dev/null 2>&1; then
        local qc=""
        qc="$(sqlite3 "$dbpath" "PRAGMA quick_check;" 2>&1 || true)"
        [[ "$qc" == "ok" ]] && report OK "SQLite" "$(basename "$dbpath") quick_check=ok" || report FAIL "SQLite" "quick_check 失败：$qc"
      else
        report WARN "SQLite" "数据库文件存在（$dbpath），但未安装 sqlite3 无法执行 quick_check"
      fi
    else
      report WARN "SQLite" "数据目录下未找到 .db 文件（可能尚未完成初始化）"
    fi
  else
    load_db_conn "$CONFIG"
    if [[ -z "$DB_P_NAME" || -z "$DB_P_USER" ]]; then
      report FAIL "数据库配置" "无法从 $CONFIG 解析 ${driver} DSN"
    elif [[ "$driver" == "mysql" ]]; then
      if command -v mysqladmin >/dev/null 2>&1; then
        if MYSQL_PWD="$DB_P_PASS" mysqladmin ping -h "$DB_P_HOST" -P "$DB_P_PORT" -u "$DB_P_USER" --connect-timeout=5 >/dev/null 2>&1; then report OK "MySQL" "${DB_P_HOST}:${DB_P_PORT}/${DB_P_NAME} 连通"; else report FAIL "MySQL" "${DB_P_HOST}:${DB_P_PORT} 连接失败"; fi
      else
        report WARN "MySQL" "未安装 mysqladmin，跳过连通性检查"
      fi
    else
      if command -v pg_isready >/dev/null 2>&1; then
        if pg_isready -h "$DB_P_HOST" -p "$DB_P_PORT" -U "$DB_P_USER" -d "$DB_P_NAME" -t 5 >/dev/null 2>&1; then report OK "PostgreSQL" "${DB_P_HOST}:${DB_P_PORT}/${DB_P_NAME} 连通"; else report FAIL "PostgreSQL" "${DB_P_HOST}:${DB_P_PORT} 连接失败"; fi
      else
        report WARN "PostgreSQL" "未安装 pg_isready，跳过连通性检查"
      fi
    fi
  fi
  local avail mb ino ipct
  avail="$(df -Pk "$APP_DIR" 2>/dev/null | awk 'NR==2 {print $4}' || true)"
  [[ "$avail" =~ ^[0-9]+$ ]] || avail=0
  mb=$((avail / 1024))
  if (( mb >= 1024 )); then report OK "磁盘" "$APP_DIR 可用 ${mb} MB"; elif (( mb >= 256 )); then report WARN "磁盘" "可用 ${mb} MB，建议保留至少 1 GB 用于升级备份"; else report FAIL "磁盘" "可用 ${mb} MB，空间不足"; fi
  ino="$(df -Pi "$APP_DIR" 2>/dev/null | awk 'NR==2 {print $5}' | tr -d '%' || true)"
  if [[ "$ino" =~ ^[0-9]+$ ]]; then
    if (( ino >= 95 )); then report WARN "inode" "已使用 ${ino}%"; else report OK "inode" "已使用 ${ino}%"; fi
  fi
  local latest_bak=""
  latest_bak="$(list_backups | head -1 || true)"
  if [[ -n "$latest_bak" ]]; then
    local bdir="$APP_DIR/installer-backups/$latest_bak"
    if ( cd "$bdir" && { command -v sha256sum >/dev/null 2>&1 && sha256sum -c SHA256SUMS --quiet; } ) >/dev/null 2>&1; then report OK "最新备份" "$latest_bak 校验通过"; else report WARN "最新备份" "$latest_bak 缺少或校验失败（可用 verify-backup 检查）"; fi
  else
    report WARN "备份" "尚未创建备份"
  fi
  if [[ -n "${SSL_CERT:-}" ]]; then
    if [[ -r "$SSL_CERT" ]] && command -v openssl >/dev/null 2>&1; then
      local end epoch now days
      end="$(openssl x509 -enddate -noout -in "$SSL_CERT" 2>/dev/null | cut -d= -f2- || true)"
      epoch="$(date -d "$end" +%s 2>/dev/null || echo 0)"
      now="$(date +%s)"
      days=$(( (epoch - now) / 86400 ))
      if (( epoch > 0 && days >= 14 )); then report OK "TLS 证书" "$SSL_CERT 剩余 ${days} 天"; elif (( epoch > 0 )); then report WARN "TLS 证书" "$SSL_CERT 将在 ${days} 天内过期"; else report WARN "TLS 证书" "无法解析证书有效期：$SSL_CERT"; fi
    else
      report WARN "TLS 证书" "无法读取或缺少 openssl：$SSL_CERT"
    fi
  fi
  local pf="$PROXY_FILE"
  [[ -n "$pf" ]] || pf="$(ls "$APP_DIR"/proxy-*-"$SERVICE".conf 2>/dev/null | head -1 || true)"
  if [[ -n "$pf" && -f "$pf" ]]; then report OK "反向代理片段" "$pf"; else report WARN "反向代理片段" "尚未生成（可加 --proxy-domain 运行 install/plan）"; fi
  if [[ -f "/etc/nginx/conf.d/${SERVICE}.conf" ]]; then
    if command -v nginx >/dev/null 2>&1 && nginx -t >/dev/null 2>&1; then report OK "Nginx" "/etc/nginx/conf.d/${SERVICE}.conf 语法通过"; else report WARN "Nginx" "存在 /etc/nginx/conf.d/${SERVICE}.conf 但 nginx -t 未通过或未安装 nginx"; fi
  fi
  if command -v getenforce >/dev/null 2>&1; then report OK "SELinux" "$(getenforce 2>/dev/null || echo unknown)"; elif [[ -d /sys/kernel/security/apparmor ]]; then report OK "AppArmor" "已加载"; fi
  if command -v timedatectl >/dev/null 2>&1; then
    local ntp=""
    ntp="$(timedatectl show -p NTPSynchronized --value 2>/dev/null || true)"
    [[ "$ntp" == "yes" ]] && report OK "时间同步" "NTP 已同步" || report WARN "时间同步" "NTP 未同步或未知（$ntp）"
  fi
  local fails=0 warns=0 i
  for i in "${!levels[@]}"; do
    [[ "${levels[$i]}" == "FAIL" ]] && fails=$((fails + 1))
    [[ "${levels[$i]}" == "WARN" ]] && warns=$((warns + 1))
  done
  if [[ "$JSON_OUTPUT" -eq 1 ]]; then
    printf '{\n  "installer_version": "%s",\n  "service": "%s",\n  "app_dir": "%s",\n  "version": "%s",\n  "summary": {"ok": %s, "warn": %s, "fail": %s},\n  "checks": [\n' \
      "$(json_escape "$INSTALLER_VERSION")" "$(json_escape "$SERVICE")" "$(json_escape "$APP_DIR")" "$(json_escape "$ver")" \
      "$(( ${#levels[@]} - fails - warns ))" "$warns" "$fails"
    for i in "${!levels[@]}"; do
      printf '    {"level":"%s","name":"%s","detail":"%s"}%s\n' "${levels[$i]}" "$(json_escape "${names[$i]}")" "$(json_escape "${details[$i]}")" "$( [[ $i -lt $(( ${#levels[@]} - 1 )) ]] && echo ',' )"
    done
    printf '  ]\n}\n'
  else
    echo "体检完成：通过 $(( ${#levels[@]} - fails - warns ))，警告 $warns，失败 $fails"
  fi
  (( fails == 0 )) || return 1
  return 0
}

cmd_list() {
  local found=0 first_json=1 u svc app ver active port driver
  if [[ "$JSON_OUTPUT" -eq 1 ]]; then printf '[\n'; fi
  for u in /etc/systemd/system/kernpad*.service; do
    [[ -f "$u" ]] || continue
    svc="$(basename "$u" .service)"
    [[ "$svc" == kernpad-backup-* ]] && continue
    app="$(sed -nE 's/^WorkingDirectory=(.*)$/\1/p' "$u" | head -1)"
    [[ -n "$app" ]] || continue
    found=1
    local bin=""
    bin="$(sed -nE 's/^ExecStart=([^ ]+).*/\1/p' "$u" | head -1)"
    ver="未安装"; [[ -x "$bin" ]] && ver="$("$bin" --version 2>/dev/null | head -1 || echo '未安装')"
    active="false"; systemctl is-active --quiet "$svc" 2>/dev/null && active="true"
    port=""; [[ -f "$app/kernpad.toml" ]] && port="$(sed -nE 's/^[[:space:]]*addr[[:space:]]*=[[:space:]]*"[^"]*:([0-9]+)".*/\1/p' "$app/kernpad.toml" | tail -1 || true)"
    if [[ -z "$port" ]]; then
      port="$(grep -E '^ExecStart=' "$u" | grep -oE ':[0-9]{2,5}' | tail -1 | tr -d ':' || true)"
    fi
    driver="sqlite"; [[ -f "$app/kernpad.toml" ]] && driver="$(sed -nE 's/^[[:space:]]*db_driver[[:space:]]*=[[:space:]]*"([^"]+)".*/\1/p' "$app/kernpad.toml" | tail -1 || true)"
    if [[ "$JSON_OUTPUT" -eq 1 ]]; then
      [[ "$first_json" -eq 1 ]] || printf ',\n'
      printf '  {"service":"%s","app_dir":"%s","version":"%s","active":%s,"port":%s,"driver":"%s"}' \
        "$(json_escape "$svc")" "$(json_escape "$app")" "$(json_escape "$ver")" "$active" "${port:-0}" "$(json_escape "${driver:-sqlite}")"
      first_json=0
    else
      printf '%-30s %-8s %-22s %-6s %s\n' "$svc" "$( [[ "$active" == "true" ]] && echo 运行中 || echo 已停止 )" "$ver" "${port:-?}" "$app"
    fi
  done
  if [[ "$JSON_OUTPUT" -eq 1 ]]; then
    [[ "$found" -eq 1 ]] && printf '\n'
    printf ']\n'
  else
    echo "安装脚本版本：$INSTALLER_VERSION"
    [[ "$found" -eq 1 ]] || echo "未在 /etc/systemd/system 中找到 kernpad*.service 实例。"
  fi
}

cmd_logs() {
  local lines="${LOG_LINES:-100}"
  if [[ -n "$ARG1" ]]; then
    [[ "$ARG1" =~ ^[0-9]+$ ]] || die "日志行数必须是数字：$ARG1"
    lines="$ARG1"
  fi
  [[ "$lines" =~ ^[0-9]+$ ]] || die "日志行数必须是数字：$lines"
  require_root
  require_cmd journalctl
  local -a jargs=(-u "$SERVICE" -n "$lines" --no-pager)
  if [[ -n "$LOG_SINCE" ]]; then jargs=(--since "$LOG_SINCE" "${jargs[@]}"); fi
  journalctl "${jargs[@]}"
}

verify_backup_dir() {
  local bdir="$1"
  [[ -f "$bdir/manifest.env" ]] || die "备份目录缺少 manifest.env：$bdir"
  if [[ -f "$bdir/SHA256SUMS" ]]; then
    if command -v sha256sum >/dev/null 2>&1; then
      ( cd "$bdir" && sha256sum -c SHA256SUMS --quiet ) || die "备份完整性校验失败：$bdir/SHA256SUMS，已中止。"
    elif command -v shasum >/dev/null 2>&1; then
      ( cd "$bdir" && shasum -a 256 -c SHA256SUMS --quiet ) || die "备份完整性校验失败：$bdir/SHA256SUMS，已中止。"
    else
      warn "缺少 sha256sum / shasum，跳过备份完整性校验。"
    fi
    ok "备份 SHA256 校验通过：$(basename "$bdir")"
  else
    warn "该备份没有 SHA256SUMS 校验清单（旧版本脚本创建），跳过完整性校验。"
  fi
  local f
  for f in data.tar.gz themes.tar.gz; do
    if [[ -f "$bdir/$f" ]]; then
      tar -tzf "$bdir/$f" >/dev/null 2>&1 || die "备份归档损坏：$bdir/$f"
    fi
  done
  if [[ -f "$bdir/db.sql.gz" ]]; then
    gzip -t "$bdir/db.sql.gz" 2>/dev/null || die "数据库备份压缩包损坏：$bdir/db.sql.gz"
  fi
  ok "备份归档结构校验通过（tar/gzip）"
}

# ------------------------- 回滚 -------------------------
cmd_rollback() {
  check_deps
  init_paths
  local -a names=()
  local name
  while IFS= read -r name; do
    [[ -n "$name" ]] && names+=("$name")
  done < <(list_backups)
  [[ ${#names[@]} -gt 0 ]] || die "没有可用于回滚的备份（目录：$APP_DIR/installer-backups）。"

  local target=""
  if [[ -n "$ARG1" ]]; then
    if [[ -f "$ARG1/manifest.env" ]]; then
      target="$(cd "$ARG1" && pwd)"
    elif [[ -f "$APP_DIR/installer-backups/$ARG1/manifest.env" ]]; then
      target="$APP_DIR/installer-backups/$ARG1"
    else
      die "找不到指定备份：$ARG1"
    fi
  else
    if [[ "$INTERACTIVE" -eq 1 ]]; then
      echo "请选择要回滚的备份："
      local i=1
      for name in "${names[@]}"; do
        printf '  %d) %s\n' "$i" "$name"
        i=$((i + 1))
      done
      read -r -p "输入编号 [1]：" pick || true
      pick="${pick:-1}"
      [[ "$pick" =~ ^[0-9]+$ ]] || die "无效编号：$pick"
      (( pick >= 1 && pick <= ${#names[@]} )) || die "编号超出范围：$pick"
      target="$APP_DIR/installer-backups/${names[$((pick - 1))]}"
    else
      target="$APP_DIR/installer-backups/${names[0]}"
    fi
  fi

  local bdir="$target"
  verify_backup_dir "$bdir"
  # shellcheck disable=SC1091
  source "$bdir/manifest.env"

  local r_app="$APP_DIR" r_bin="$BIN_PATH" r_cfg="$CONFIG_PATH" r_unit="$UNIT_PATH" r_data="$DATA_DIR"
  echo "即将回滚到备份：$(basename "$bdir")"
  echo "  旧版本：${OLD_VERSION:-未知}"
  echo "  数据备份：$( [[ "${HAS_DATA:-0}" == "1" ]] && echo 会恢复 || echo 无 )"
  echo "  数据库备份：$( [[ -f "$bdir/db.sql.gz" ]] && echo 会恢复 || echo 无 )"
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 将停止服务 $SERVICE，恢复程序/配置/systemd/数据/主题，恢复数据库后重启并做健康检查。"
    return 0
  fi
  if [[ "${DB_DRIVER:-sqlite}" != "sqlite" ]]; then
    if [[ -f "$bdir/db.sql.gz" ]]; then
      say "当前备份使用 ${DB_DRIVER} 数据库：回滚将通过 mysql/psql 客户端自动导入 db.sql.gz。"
      if [[ "${DB_DRIVER:-}" == "mysql" ]] && ! command -v mysql >/dev/null 2>&1; then
        warn "未安装 mysql 客户端，无法自动导入数据库备份；请先在宝塔/1Panel 恢复升级前的数据库备份，否则旧程序可能无法启动。"
      elif [[ "${DB_DRIVER:-}" == "postgres" ]] && ! command -v psql >/dev/null 2>&1; then
        warn "未安装 psql 客户端，无法自动导入数据库备份；请先在宝塔/1Panel 恢复升级前的数据库备份，否则旧程序可能无法启动。"
      fi
    else
      warn "当前备份使用 ${DB_DRIVER} 数据库，但没有 db.sql.gz 数据库逻辑备份；只恢复文件（程序/配置/主题/data 文件）。如新版本已执行数据库迁移，请先在宝塔/1Panel 恢复升级前的数据库备份，否则旧程序可能无法启动。"
    fi
  fi
  confirm "确认停止服务并回滚到该备份？" || die "已取消回滚。"

  if systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
    say "停止服务 $SERVICE…"
    systemctl stop "$SERVICE"
  fi
  SERVICE_WAS_STOPPED=1
  mkdir -p "${r_data}" 2>/dev/null || true
  date -u +%Y-%m-%dT%H:%M:%SZ > "${r_data}/update.pending" 2>/dev/null || true

  if [[ -f "$bdir/kernpad" ]]; then
    mkdir -p "$(dirname "$r_bin")"
    local tmpbin="${r_bin}.rollback.$$"
    cp -f "$bdir/kernpad" "$tmpbin"
    chmod 0755 "$tmpbin"
    mv -f "$tmpbin" "$r_bin"
    ok "已恢复程序：$r_bin"
  else
    warn "备份中没有旧二进制，保留当前程序。"
  fi

  if [[ "${HAS_CONFIG:-0}" == "1" && -f "$bdir/kernpad.toml" ]]; then
    mkdir -p "$(dirname "$r_cfg")"
    cp -f "$bdir/kernpad.toml" "$r_cfg"
    chmod 600 "$r_cfg"
    ok "已恢复配置：$r_cfg"
  elif [[ "${HAS_CONFIG:-0}" == "0" ]]; then
    rm -f "$r_cfg"
  fi

  if [[ "${HAS_UNIT:-0}" == "1" && -f "$bdir/kernpad.service" ]]; then
    mkdir -p "$(dirname "$r_unit")"
    cp -f "$bdir/kernpad.service" "$r_unit"
    chmod 644 "$r_unit"
    ok "已恢复 systemd 服务文件：$r_unit"
  fi

  if [[ "${HAS_DATA:-0}" == "1" && -f "$bdir/data.tar.gz" ]]; then
    say "恢复数据目录：$r_data（会替换当前数据目录中的文件）…"
    is_safe_dir "$r_data" || die "备份里的数据目录不安全：$r_data"
    local dparent dname
    dparent="$(dirname "$r_data")"
    dname="$(basename "$r_data")"
    rm -rf -- "$r_data"
    mkdir -p "$dparent"
    tar -xzf "$bdir/data.tar.gz" -C "$dparent" || die "解压数据备份失败。"
    ok "已恢复数据目录：$r_data"
  elif [[ -f "$bdir/data.tar.gz" ]]; then
    say "备份包含 data.tar.gz，但 manifest 标记为不恢复；跳过。"
  fi

  if [[ "${HAS_THEMES:-0}" == "1" && -f "$bdir/themes.tar.gz" ]]; then
    say "恢复主题目录：$r_app/themes…"
    rm -rf -- "$r_app/themes"
    tar -xzf "$bdir/themes.tar.gz" -C "$r_app" || die "解压主题备份失败。"
    ok "已恢复主题目录。"
  fi

  # 恢复外置数据库逻辑备份（升级前导出的 db.sql.gz）
  CONFIG="$r_cfg"
  DATA_DIR="$r_data"
  if [[ -f "$bdir/db.sql.gz" ]]; then
    restore_external_db "$bdir" || die "数据库恢复失败，已中止回滚。请检查数据库连接或手动导入 $bdir/db.sql.gz。"
  elif [[ "${DB_DRIVER:-sqlite}" != "sqlite" ]]; then
    warn "该备份未包含 ${DB_DRIVER} 数据库逻辑备份（db.sql.gz），仅恢复文件；如新版本已迁移数据库，请先手工恢复数据库备份。"
  fi
  if [[ "$(current_driver)" == "sqlite" && "${HAS_DATA:-0}" == "1" ]]; then
    sqlite_integrity_check || warn "回滚后的 SQLite 完整性检查未通过，请检查备份与磁盘。"
  fi

  if id -u "$SERVICE_USER" >/dev/null 2>&1; then
    mkdir -p "$r_app/logs" "$r_app/installer-backups" "$r_app/themes"
    chown "$SERVICE_USER:$SERVICE_USER" "$r_app" "$r_app/logs" "$r_app/themes" 2>/dev/null || true
    chown -R "$SERVICE_USER:$SERVICE_USER" "$r_app/themes" "$r_app/logs" 2>/dev/null || true
    [[ -d "$r_data" ]] && chown -R "$SERVICE_USER:$SERVICE_USER" "$r_data" 2>/dev/null || true
    [[ -f "$r_bin" ]] && chown "$SERVICE_USER:$SERVICE_USER" "$r_bin" 2>/dev/null || true
    [[ -f "$r_cfg" ]] && chown "$SERVICE_USER:$SERVICE_USER" "$r_cfg" 2>/dev/null || true
  fi

  systemctl daemon-reload
  systemctl enable "$SERVICE" >/dev/null 2>&1 || true
  systemctl restart "$SERVICE"
  SERVICE_WAS_STOPPED=0

  # 恢复后重新探测端口
  APP_DIR="$r_app"
  BIN="$r_bin"
  CONFIG="$r_cfg"
  UNIT="$r_unit"
  DATA_DIR="$r_data"
  PORT=""
  detect_port
  if health_check; then
    ok "回滚完成，健康检查通过：http://127.0.0.1:${PORT}/healthz"
    ok "当前版本：$(current_version "$BIN")"
  else
    warn "回滚后健康检查失败，最近日志："
    journalctl -u "$SERVICE" -n 40 --no-pager 2>/dev/null || true
    exit 1
  fi
}

# ------------------------- 卸载 -------------------------
cmd_uninstall() {
  check_deps
  init_paths
  detect_existing
  detect_port
  if [[ "$PURGE_ALL" -eq 1 ]]; then PURGE_DATA=1; REMOVE_USER=1; UNINSTALL_BACKUP=0; fi
  if [[ "$EXISTING" -eq 0 ]]; then
    # 之前卸载时保留了数据目录/备份；允许之后用 --purge-data / --purge-all 继续彻底清理。
    if [[ "$PURGE_DATA" -eq 1 && -d "$APP_DIR" ]]; then
      EXISTING=1
    else
      echo "没有检测到 Kernpad 安装（$APP_DIR 下未发现程序/配置/服务文件）。"
      return 0
    fi
  fi
  if [[ "$REMOVE_USER" -eq 1 && "$PURGE_DATA" -eq 0 ]]; then
    warn "--remove-user 仅在删除数据（--purge-data / --purge-all）时生效；否则将保留系统用户。"
    REMOVE_USER=0
  fi
  if [[ "$PLAN_ONLY" -eq 1 ]]; then
    echo "[plan] 将卸载 $SERVICE（$APP_DIR）："
    echo "  停止并禁用服务、删除 systemd 单元"
    [[ "$UNINSTALL_BACKUP" -eq 1 ]] && echo "  卸载前创建最终备份（$APP_DIR/installer-backups）"
    echo "  删除程序/配置$([[ "$PURGE_DATA" -eq 1 ]] && echo '，并删除全部数据与安装目录' || echo '，保留数据目录与备份')"
    [[ "$REMOVE_USER" -eq 1 ]] && echo "  删除系统用户 $SERVICE_USER"
    echo "  清理关联的定时备份 unit、日志轮转与生成的反向代理配置（如为 --purge-all）"
    return 0
  fi

  if [[ "$PURGE_DATA" -eq 0 && "$INTERACTIVE" -eq 1 && "$ASSUME_YES" -eq 0 ]]; then
    local ans=""
    read -r -p "是否同时删除全部数据（数据库、媒体、主题、备份）？[y/N]：" ans || true
    if [[ "$ans" =~ ^([yY]|yes|YES|是)$ ]]; then
      PURGE_DATA=1
    fi
  fi

  if [[ "$PURGE_DATA" -eq 1 ]]; then
    confirm "确认卸载 Kernpad 并删除全部数据（不可恢复）？" || die "已取消卸载。"
  else
    confirm "确认卸载 Kernpad 服务？数据会保留。" || die "已取消卸载。"
  fi

  say "停止并禁用服务 $SERVICE…"
  systemctl disable --now "$SERVICE" >/dev/null 2>&1 || systemctl stop "$SERVICE" >/dev/null 2>&1 || true
  # 停掉定时备份并做卸载前最终备份
  systemctl disable --now "kernpad-backup-${SERVICE}.timer" >/dev/null 2>&1 || true
  if [[ "$UNINSTALL_BACKUP" -eq 1 && -f "$BIN" ]]; then
    say "卸载前创建最终备份…"
    if create_backup; then
      ok "最终备份已创建：$BACKUP_DIR"
    else
      warn "卸载前最终备份失败，继续卸载；如需取消可按 Ctrl+C…"
      sleep 2
    fi
  fi
  rm -f "$UNIT"
  rm -f "/etc/systemd/system/kernpad-backup-${SERVICE}.service" "/etc/systemd/system/kernpad-backup-${SERVICE}.timer" 2>/dev/null || true
  rm -f "/etc/systemd/system/${SERVICE}-cert-renew.service" "/etc/systemd/system/${SERVICE}-cert-renew.timer" 2>/dev/null || true
  rm -f "/etc/logrotate.d/${SERVICE}" 2>/dev/null || true
  systemctl daemon-reload >/dev/null 2>&1 || true

  if [[ "$PURGE_ALL" -eq 1 ]]; then
    rm -f "/etc/nginx/conf.d/${SERVICE}.conf" 2>/dev/null || true
    if [[ -n "${PANEL_CONF_DIR:-}" && -n "${PANEL:-}" ]]; then rm -f "${PANEL_CONF_DIR}/${SERVICE}.conf" 2>/dev/null || true; fi
    rm -f "/etc/logrotate.d/${SERVICE}" 2>/dev/null || true
    local other_units=0
    local u
    for u in /etc/systemd/system/kernpad*.service; do
      [[ -f "$u" ]] || continue
      other_units=$((other_units + 1))
    done
    if [[ "$other_units" -eq 0 ]]; then
      rm -f "$AUDIT_LOG" 2>/dev/null || true
    fi
    systemctl daemon-reload >/dev/null 2>&1 || true
  fi

  if [[ "$PURGE_DATA" -eq 1 ]]; then
    warn "正在删除全部数据目录与安装目录…"
    [[ -f "$CONFIG" ]] && rm -f "$CONFIG"
    [[ -f "$BIN" ]] && rm -f "$BIN"
    if [[ -d "$DATA_DIR" ]]; then safe_rm_rf "$DATA_DIR"; fi
    if [[ -d "$APP_DIR" ]]; then safe_rm_rf "$APP_DIR"; fi
    if [[ "$REMOVE_USER" -eq 1 ]] && id -u "$SERVICE_USER" >/dev/null 2>&1; then
      if userdel "$SERVICE_USER" 2>/dev/null; then
        ok "已删除系统用户：$SERVICE_USER"
      else
        warn "删除系统用户 $SERVICE_USER 失败（可能有进程占用或其他实例正在使用）。"
      fi
    else
      ok "已卸载 Kernpad 并删除数据。系统用户 $SERVICE_USER 已保留，如需删除请执行：userdel $SERVICE_USER"
    fi
  else
    [[ -f "$BIN" ]] && rm -f "$BIN"
    [[ -f "$CONFIG" ]] && rm -f "$CONFIG"
    ok "已卸载 Kernpad 程序与 systemd 服务。"
    echo "数据与主题、备份已保留："
    echo "  数据目录：$DATA_DIR"
    echo "  主题目录：$APP_DIR/themes"
    echo "  升级备份：$APP_DIR/installer-backups"
    echo "如需彻底删除，可之后执行：bash $0 uninstall --purge-data --yes"
  fi
  [[ "$PURGE_ALL" -eq 1 ]] && rm -f "/etc/systemd/system/kernpad-backup-${SERVICE}.service" "/etc/systemd/system/kernpad-backup-${SERVICE}.timer" 2>/dev/null || true
}

# ------------------------- 交互菜单 -------------------------
cmd_web() {
  check_deps
  init_paths
  validate_port "$WEB_PORT"
  local web_bin=""
  web_bin="$(find_local_binary || true)"
  if [[ -z "$web_bin" && -f "$BIN" ]]; then
    web_bin="$BIN"
  fi
  [[ -n "$web_bin" ]] || die "找不到 Kernpad 二进制。请把 kernpad-linux-amd64 放到脚本同目录（$SCRIPT_DIR）后重试。"
  chmod +x "$web_bin" 2>/dev/null || true
  say "正在启动 Kernpad 图形安装界面（按 Ctrl+C 停止）…"
  exec "$web_bin" installer -script "$SCRIPT_DIR/install.sh" -binary "$web_bin" -app-dir "$APP_DIR" -addr "0.0.0.0:${WEB_PORT}"
}

show_menu() {
  if [[ ! -t 0 ]]; then
    usage
    exit 1
  fi
  while true; do
    echo
    echo "=============================================="
    echo "        Kernpad 一键安装 / 管理脚本"
    echo "=============================================="
    echo "  应用目录：$APP_DIR"
    echo "  systemd 服务：$SERVICE"
    echo "=============================================="
    echo "  1) 安装 / 升级 Kernpad"
    echo "  2) 查看服务状态"
    echo "  3) 系统体检（doctor）"
    echo "  4) 查看最近日志"
    echo "  5) 立即创建一次备份"
    echo "  6) 查看备份 / 回滚"
    echo "  7) 校验最新备份"
    echo "  8) 预演安装 / 升级（不做修改）"
    echo "  9) 列出本机 Kernpad 实例"
    echo " 10) 打开网页图形安装 / 管理界面"
    echo " 11) 更新安装脚本自身"
    echo " 12) 卸载 Kernpad"
    echo " 13) 查看安装脚本版本"
    echo "  q) 退出"
    echo "=============================================="
    local choice=""
    read -r -p "请选择 [1-13/q]：" choice || exit 0
    case "$choice" in
      1)
        check_deps
        do_install
        read -r -p "按回车返回菜单…" _ || true
        ;;
      2)
        cmd_status
        read -r -p "按回车返回菜单…" _ || true
        ;;
      3)
        ( cmd_doctor ) || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      4)
        cmd_logs || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      5)
        check_deps
        cmd_backup_only || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      6)
        check_deps
        cmd_backups
        if [[ -n "$(list_backups | head -1)" ]]; then
          echo
          ( cmd_rollback ) || true
        fi
        read -r -p "按回车返回菜单…" _ || true
        ;;
      7)
        ( ARG1=""; cmd_verify_backup ) || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      8)
        ( PLAN_ONLY=1; do_install ) || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      9)
        cmd_list
        read -r -p "按回车返回菜单…" _ || true
        ;;
      10)
        ( cmd_web ) || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      11)
        local su_src=""
        read -r -p "请输入新版 install.sh 的文件路径或 URL（留空取消）：" su_src || true
        if [[ -n "$su_src" ]]; then
          ( ARG1="$su_src"; cmd_self_update ) || true
        fi
        read -r -p "按回车返回菜单…" _ || true
        ;;
      12)
        ( cmd_uninstall ) || true
        read -r -p "按回车返回菜单…" _ || true
        ;;
      13)
        echo "Kernpad 安装脚本（installer ${INSTALLER_VERSION}）"
        read -r -p "按回车返回菜单…" _ || true
        ;;
      q|Q|0)
        exit 0
        ;;
      *)
        echo "无效选项：$choice"
        ;;
    esac
  done
}

# ------------------------- 主入口 -------------------------
main() {
  resolve_service_name
  if [[ "$ACTION" == "plan" ]]; then
    PLAN_ONLY=1
    ACTION="install"
  fi
  if [[ "$PLAN_ONLY" -eq 1 && -z "$ACTION" ]]; then ACTION="install"; fi
  if [[ -z "$ACTION" ]]; then
    if [[ "$HAS_OPTS" -eq 0 ]]; then
      acquire_lock
      show_menu
      exit 0
    fi
    ACTION="install"
  fi

  case "$ACTION" in
    menu)
      acquire_lock
      show_menu
      ;;
    install|upgrade)
      acquire_lock
      check_deps
      do_install
      audit "result=ok"
      ;;
    status)
      cmd_status
      ;;
    backups)
      cmd_backups
      ;;
    doctor)
      cmd_doctor
      ;;
    list)
      cmd_list
      ;;
    backup)
      acquire_lock
      cmd_backup_only
      audit "result=ok"
      ;;
    verify-backup)
      cmd_verify_backup
      ;;
    self-update)
      acquire_lock
      cmd_self_update
      ;;
    version)
      echo "Kernpad 安装脚本（installer ${INSTALLER_VERSION}）"
      ;;
    rollback)
      acquire_lock
      cmd_rollback
      audit "result=ok"
      ;;
    logs)
      cmd_logs
      ;;
    uninstall)
      acquire_lock
      cmd_uninstall
      audit "result=ok"
      ;;
    web)
      cmd_web
      ;;
    cert)
      acquire_lock
      check_deps
      cmd_cert
      audit "result=ok"
      ;;
    *)
      die "未知操作：$ACTION"
      ;;
  esac
}

main "$@"
