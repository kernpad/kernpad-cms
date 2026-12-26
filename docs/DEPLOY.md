# 部署与运维

Kernpad 是单二进制应用。最小部署只需一个可执行文件和一个可写数据目录；也可以用脚本安装为 systemd 服务，或使用 Docker Compose。生产环境建议由反向代理终止 TLS，并让 Kernpad 只监听回环地址或容器内部网络。

## 1. 本机或直接运行

```bash
./kernpad -addr 127.0.0.1:8080
```

首次打开站点会进入 `/install` 安装向导。命令行参数：

| 参数 | 说明 |
| --- | --- |
| `-config <file>` | TOML 配置文件，默认 `kernpad.toml`（不存在时使用默认值与环境变量） |
| `-addr <host:port>` | 监听地址，覆盖配置与环境变量 |
| `-migrate-db <file.kpjson>` | 将逻辑备份导入当前配置的数据库后退出（跨引擎迁移前请停机并备份） |
| `-version` | 输出 `Kernpad 1.0.0` 后退出 |
| `-open` | 启动后在默认浏览器打开站点 |

常用环境变量（优先级高于配置文件）：

| 变量 | 说明 | 默认 |
| --- | --- | --- |
| `KERNPAD_ADDR` | 监听地址 | 配置层 `:8080`；`start.bat` 与安装器使用 `127.0.0.1:8080` |
| `KERNPAD_BASE_URL` | 对外站点地址，用于绝对链接、RSS、站点地图与邮件 | 空 |
| `KERNPAD_DATA_DIR` | 数据目录 | `data` |
| `KERNPAD_DB_DRIVER` | `sqlite` / `mysql` / `postgres` | `sqlite` |
| `KERNPAD_DSN` | MySQL/PostgreSQL 连接串 | 空 |
| `KERNPAD_DB` / `KERNPAD_MEDIA_DIR` / `KERNPAD_PLUGIN_DIR` / `KERNPAD_BACKUP_DIR` / `KERNPAD_THEME_DIR` | 数据库、媒体、插件、备份、主题目录 | 基于数据目录或 `themes` |
| `KERNPAD_ENV` / `KERNPAD_LOG_LEVEL` / `KERNPAD_LOG_FILE` | 运行环境、日志级别、轮转日志文件 | `production` / `info` / 空 |
| `KERNPAD_COOKIE_SECURE` | 强制 Secure Cookie；TLS 在反向代理终止时可设为 `1` | `false` |
| `KERNPAD_ACME_DOMAIN` / `KERNPAD_ACME_EMAIL` | 内置 ACME 自动签证书（HTTP-01 需要 80 与监听端口对公网可达） | 空 |
| `KERNPAD_SECRET` | 会话签名密钥 | 首次启动生成 |

完整配置键见 `config.example.toml`；Redis、Meilisearch、对象存储、HA 等集成变量见 `.env.example` 与 `docs/API.md`。

## 2. 安装脚本（Linux / systemd）

发行目录里的 `install.sh` 是自包含安装器，支持交互菜单、命令行与内置网页安装界面。

```bash
sudo bash install.sh                        # 交互菜单
sudo bash install.sh plan --port 8080      # 只预演，不改系统
sudo bash install.sh install --yes --port 8080 --base-url https://blog.example.com
sudo bash install.sh web                    # 带一次性令牌的网页安装器
sudo bash install.sh status --json          # 服务与版本状态
sudo bash install.sh doctor --json          # 依赖、权限、端口、健康、备份体检
sudo bash install.sh upgrade --yes --binary /tmp/kernpad-linux-amd64
sudo bash install.sh rollback --yes         # 回滚最近一次升级前备份
sudo bash install.sh backups --json
sudo bash install.sh logs --lines 200
```

常用安装选项：`--binary`、`--app-dir`（默认 `/opt/kernpad`）、`--service`、`--data-dir`、`--port`、`--base-url`、`--driver sqlite|mysql|postgres`、`--dsn`、`--db-host/--db-port/--db-name/--db-user/--db-pass`、`--proxy-domain`、`--proxy-type nginx|caddy`、`--acme-domain`、`--acme-email`、`--acme-webroot`、`--acme-staging`、`--backup-schedule`、`--backup-remote`。完整列表以 `bash install.sh --help` 为准。

- 新安装默认创建独立系统用户 `kernpad`，服务只监听 `127.0.0.1:<port>`，使用 `-reuseport`。
- 升级前自动保存二进制、配置、systemd unit、数据、主题到 `<app-dir>/installer-backups/<时间戳>/`，并创建保护备份。
- 升级优先零停机：先拉起候选实例并轮询 `/healthz`，健康后再切换服务；失败时恢复旧二进制。可用 `--allow-downtime` 关闭。
- 外部数据库的备份与回滚依赖服务器上的 `mysqldump/pg_dump`、`mysql/psql`；升级前请确认客户端已安装。
- 安装脚本支持 `cert` 申请/续期 ACME 证书，以及 `plan`、`doctor`、`list`、`backup`、`verify-backup`、`self-update` 等维护子命令。

## 3. 反向代理与 HTTPS

让 Kernpad 只监听回环地址，由 Nginx、Caddy 或 OpenResty 反代并终止 TLS：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
}
```

- 后台「设置 → 站点」把站点地址填为 `https://你的域名`。
- Kernpad 仅在连接对端是回环或私网地址时采信 `X-Forwarded-For`，并取最右一跳作为客户端 IP；不要把不可信来源直接暴露在这些代理头之后。
- WAF 在匿名页面缓存读取之前执行；静态资源（`/assets/`、`/themes/`、`/media/`、`/uploads/`、`/favicon.ico`、`/healthz`、`/metrics`）不消耗每 IP 限速预算。
- `/metrics` 默认可被公网访问，如无 Prometheus 采集需求建议在反代为它加访问控制。
- 需要内置 ACME 时配置域名/邮箱并确保 80 与监听端口可达；如果使用 CDN，回源 Host 应指向站点域名。

## 4. Docker 与完整栈

```bash
cp .env.example .env        # 按需修改密码、端口、BASE_URL
docker compose up -d --build
curl -fsS http://127.0.0.1:8080/healthz
```

- 多阶段构建：Node 构建管理后台 → Go 静态编译 → Alpine 运行（非 root）。
- 默认数据卷为 `kernpad-data:/app/data`；升级前先备份，再重建镜像并启动。
- 独立数据库：`docker compose --profile mysql up -d`，并在 `.env` 设置 `KERNPAD_DB_DRIVER=mysql`、`KERNPAD_DSN`、`KERNPAD_MYSQL_PASSWORD`、`KERNPAD_MYSQL_ROOT_PASSWORD`。
- 共享缓存：`--profile cache`，设置 `KERNPAD_REDIS_PASSWORD`；搜索：`--profile search`，设置 `KERNPAD_MEILI_KEY`。
- 完整栈也可用 `./scripts/docker-deploy.sh --full`（附加 `--with-cache` / `--with-search` / `--with-mysql` 可选组合）；ARM64 可用 `--arm64`。
- 健康检查走 `/healthz`；升级后若出现运行异常，保留数据卷并按备份恢复流程处理。

## 5. Docker HA（双副本 + 真实域名 HTTPS + 检索/对象存储）

`docker-compose.ha.yml` 与 `deploy/Caddyfile.ha`、`deploy/Caddyfile.ha-tls` 提供参考编排：两个 Kernpad 副本（`kernpad-a`、`kernpad-b`）共享 MySQL、Redis、Meilisearch 和 RustFS（S3 兼容对象存储），由 Caddy 负载均衡。该方案需要 Docker Compose，不依赖 Swarm。

1. 准备服务器（建议至少 4 GB 内存；HA 固定使用 `172.30.0.0/24` 网络，若与宿主网络冲突请先调整 compose 与 Caddy 配置）。
2. 把项目源码与 `docker-compose.ha.yml` 放到服务器目录，复制 `.env.example` 为 `.env`，至少设置：
   - `KERNPAD_VERSION=1.0.0`、`KERNPAD_IMAGE=kernpad:1.0.0`
   - `KERNPAD_MYSQL_PASSWORD`、`KERNPAD_MYSQL_ROOT_PASSWORD`、`KERNPAD_REDIS_PASSWORD`、`KERNPAD_MEILI_KEY`
   - `KERNPAD_STORAGE_ACCESS_KEY`、`KERNPAD_STORAGE_SECRET_KEY`
   - `KERNPAD_HA_DOMAIN=你的域名`、`KERNPAD_BASE_URL=https://你的域名:HTTPS端口`、`KERNPAD_STORAGE_ENDPOINT=https://你的域名:S3_HTTPS端口`（仅用 HTTP 调试时用 `http://` 与 HTTP 端口）
3. 准备证书：把覆盖该域名的 `fullchain.pem`、`privkey.pem` 放入 `deploy/certs/`（或设置 `KERNPAD_HA_CERT_DIR` 指向证书目录），并设置 `KERNPAD_HA_CADDYFILE=./deploy/Caddyfile.ha-tls`。只用 HTTP 测试则保持默认 `Caddyfile.ha` 与 `KERNPAD_HA_HTTP_PORT`。
4. 启动、查看状态与升级：

```bash
bash scripts/docker-ha-up.sh up       # 构建镜像；启动共享服务；顺序启动两个副本；启动 Caddy
bash scripts/docker-ha-up.sh status
bash scripts/docker-ha-up.sh logs
bash scripts/docker-ha-up.sh update   # 先重建 kernpad-b 并等健康，再重建 kernpad-a
```

- 首次启动请等共享服务健康、完成各副本数据库迁移后再访问站点；旧版并发迁移竞争已通过数据库迁移咨询锁解决。
- `update` 时 Caddy 会在两个健康副本之间重试和轮转；不会出现两个副本同时重建。证书需要自行续期并重载（Caddy `admin off`，重载方式取决于你的证书管理方式）。
- 数据持久化：MySQL、Redis、Meilisearch、RustFS 与 Kernpad 共享卷在 compose 命名卷里；生产请自行做卷备份与监控，或把对象存储替换为外部 S3 服务。
- HA 编排没有自动故障切换、跨主机复制或云负载均衡；它解决的是同一主机上双副本滚动升级与共享状态。需要主机级 HA 时请结合云负载均衡、多主机编排与外部数据库/对象存储。

## 6. 升级、恢复与故障排查

- 图形/网页安装器：`bash install.sh web --web-port 18090 --app-dir /tmp/kernpad-demo` 可做隔离演练；安装器支持数据库连接测试、环境预检、HTTPS 证书参数、日志下载与升级前预检。令牌只在进程内存中，操作完成后请关闭页面和临时放行端口。
- 升级前建议手动创建整站备份（后台「运维 → 备份」，或 `install.sh backup`）。升级前写入 `data/update.pending`；启动时 `RecoverInterruptedUpdate` 会清理临时文件，必要时从 `.bak` 恢复，并写 `data/update-state.json`，结果可在 `/api/v1/ops/observability` 的 `update_recovery` 查看。
- 端口被占用时用 `-addr 127.0.0.1:8081` 或停止占用进程；`healthz` 不通先看 `journalctl -u kernpad -n 80 --no-pager` 或 `install.sh logs`。
- 反代后登录出现 403/CSRF：检查站点地址是否为实际 HTTPS 域名、代理是否保留 Host/转发协议、对端是否为可信私网/回环地址。
- 上传失败先检查应用上限与反代 `client_max_body_size`；媒体分片上传不受单请求总大小限制。
- 邮件失败先配置 SMTP 并在设置页发送测试邮件；465 使用隐式 TLS，587 使用 STARTTLS，未配置时邮件队列/通知会降级。

## 7. 开发与验证

```powershell
go test ./...
go vet ./...
cd web\admin; pnpm install; pnpm build
# 另起隔离实例后：
cd ..\..\e2e; npm install; npx playwright install chromium firefox webkit; npx playwright test
node scripts\load-smoke.mjs --base http://127.0.0.1:8080 --duration 10 --concurrency 10
```

完整 API 契约见 [API.md](API.md)，当前边界与产品取舍见 [REMAINING.md](REMAINING.md)，当前发布说明见 [RELEASE-v1.0.0.md](RELEASE-v1.0.0.md)。
