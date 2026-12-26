#!/usr/bin/env bash
# 服务器侧每日冒烟：只读检查，不写业务数据。
# 用法：bash smoke-server.sh [base_url]
set -u
BASE="${1:-http://127.0.0.1:18080}"
LOG="/var/log/kernpad-smoke.log"
FAIL=0

say() { printf '%s %s\n' "$(date '+%F %T')" "$*" | tee -a "$LOG"; }
check() { # name expected actual
  local name="$1" want="$2" got="$3"
  if [ "$got" = "$want" ]; then say "PASS $name ($got)"; else say "FAIL $name want=$want got=$got"; FAIL=$((FAIL+1)); fi
}
contains() { # name needle haystack
  local name="$1" needle="$2" hay="$3"
  case "$hay" in *"$needle"*) say "PASS $name";; *) say "FAIL $name missing:$needle"; FAIL=$((FAIL+1));; esac
}

say "=== kernpad smoke start base=$BASE ==="
check "systemd active" "active" "$(systemctl is-active kernpad 2>/dev/null)"
HB="$(curl -fsS --max-time 8 "$BASE/healthz" 2>/dev/null || true)"
contains "healthz status" '"status":"ok"' "$HB"
HOME_HTML="$(curl -fsS --max-time 10 "$BASE/" 2>/dev/null || true)"
contains "home title" "<title>" "$HOME_HTML"
contains "home brand" "Kernpad" "$HOME_HTML"
LOGIN_CODE="$(curl -s -o /dev/null -w '%{http_code}' --max-time 8 "$BASE/admin/login")"
check "admin login page" "200" "$LOGIN_CODE"
SM="$(curl -fsS --max-time 10 "$BASE/sitemap.xml" 2>/dev/null || true)"
contains "sitemap absolute" "<loc>" "$SM"
MAN="$(curl -fsS --max-time 8 "$BASE/manifest.webmanifest" 2>/dev/null || true)"
contains "manifest name" '"name"' "$MAN"
SW_CODE="$(curl -s -o /dev/null -w '%{http_code}' --max-time 8 "$BASE/sw.js")"
check "service worker" "200" "$SW_CODE"
USED="$(df -P /opt/kernpad 2>/dev/null | awk 'NR==2{gsub("%","",$5);print $5}')"
if [ -n "${USED:-}" ] && [ "$USED" -lt 90 ]; then say "PASS disk usage ${USED}%"; else say "FAIL disk usage ${USED:-unknown}%"; FAIL=$((FAIL+1)); fi

NEWEST="$(find /opt/kernpad/data/backups -name '*.db*' -o -name '*.kpjson*' 2>/dev/null | xargs -r ls -t 2>/dev/null | head -1)"
if [ -n "${NEWEST:-}" ]; then
  AGE_H=$(( ( $(date +%s) - $(stat -c %Y "$NEWEST") ) / 3600 ))
  if [ "$AGE_H" -le 48 ]; then say "PASS newest backup ${AGE_H}h $(basename "$NEWEST")"; else say "WARN newest backup ${AGE_H}h"; fi
else
  say "WARN no backup files yet"
fi

if [ "$FAIL" -gt 0 ] && [ -r /opt/kernpad/data/smoke.token ]; then
  PAYLOAD="$(grep ' FAIL ' "$LOG" | tail -n 20 | sed 's/"/\\"/g' | paste -sd ';' -)"
  curl -fsS --max-time 8 -X POST "$BASE/api/v1/ops/smoke/report" \
    -H "X-Kernpad-Smoke-Token: $(cat /opt/kernpad/data/smoke.token)" \
    -H 'Content-Type: application/json' \
    --data "{\"host\":\"$(hostname)\",\"failed\":[\"$PAYLOAD\"],\"note\":\"/var/log/kernpad-smoke.log\"}" >/dev/null 2>&1 \
    || say "WARN alert report failed"
fi

say "=== kernpad smoke done failures=$FAIL ==="
exit $((FAIL > 0 ? 1 : 0))
