# Kernpad

Kernpad 是一个可自托管的单二进制内容与社区系统：前台由 Go `html/template` 主题服务端渲染，后台是内嵌的 Vue 3 + Element Plus 单页应用。站点数据、主题、插件与备份默认都保存在本地，既能在笔记本上双击运行，也能用 systemd、Docker 或 Docker Compose 部署到服务器。

- **内容与页面**：Markdown 编辑器、草稿与定时发布、修订对比与回滚、预览链接、回收站、自定义内容类型与字段、分类/标签/系列、Markdown/WXR/CSV 导入导出。
- **主题与外观**：Nova、Lumen 主题，五类落地页模板（作品集、产品、文档、活动、个人主页），菜单与页脚小工具，主题在线编辑、压缩包安装与导出，中英双语界面。
- **媒体**：多选与拖放上传、自动缩略图和社交分享图、WebP 转码、裁剪、水印、EXIF 清理、文件夹、引用计数与安全替换、分片续传、批量删除与批量优化。
- **社区与会员**：嵌套评论、评论审核与敏感词、图形验证码、读者账号与会员到期时间、邮件订阅与通知、读者投稿、多步骤/条件表单、Webmention、隐私同意与读者数据导出/删除。
- **审核与 AI**：多级审核流、批量通过/驳回、SLA 提醒、优先级评分与智能分派；OpenAI 兼容接口的写作助手（摘要、标题、续写、润色）、批量 AI 任务、提示词模板、额度/用量统计与预算预警，未配置外部 AI 时可用内置规则引擎。
- **扩展生态**：WebAssembly（wazero）插件、Hook/超时/内存/熔断保护、Ed25519 插件签名、插件依赖与自动更新、主题与插件市场中心（索引、举报、下架、评分、账单记录）。
- **运维与数据保护**：整站备份与加密、定时恢复点、整站增量备份、SQLite WAL 事务日志 PITR 与异地镜像、备份演练和灾备编排、可观测指标与慢查询、邮件队列、对象存储、多实例锁/共享缓存/主节点选举。
- **安全**：Argon2id 密码、随机会话、CSRF 双提交、CSP nonce、默认启用 WAF/速率限制、登录限流与风险告警、TOTP 两步验证与恢复码、Passkey、邮箱验证码、OAuth/OIDC/SAML SP/LDAP/SCIM、API 令牌作用域、审计哈希链、敏感设置静态加密与 KMS 包裹、可选 ClamAV 扫描。

完整接口契约见 [docs/API.md](docs/API.md)，部署与运维说明见 [docs/DEPLOY.md](docs/DEPLOY.md)，当前版本的已知边界与取舍见 [docs/REMAINING.md](docs/REMAINING.md)，当前发布说明见 [docs/RELEASE-v1.0.0.md](docs/RELEASE-v1.0.0.md)。

## 当前版本

| 项目 | 值 |
| --- | --- |
| 版本 | **1.0.0** |
| 源码默认值 | `assets.go` 的 `Version` |
| 构建覆盖 | `-ldflags "-X kernpad.Version=<版本>"` |
| 查看版本 | `kernpad -version` 输出 `Kernpad 1.0.0` |
| 数据库迁移 | `internal/db/migrations/{sqlite,mysql,postgres}` |

版本比较保留对早期旧纪元的兼容：旧纪元整体排在 1.x 之前；当前纪元内按数字逐段比较（1.10.0 > 1.9.0）。`internal/update`、插件/主题自动更新与 `scripts/install.sh` 使用同一规则，具体实现与测试见 `internal/update`、`internal/server` 与 `scripts/install.sh`。发布文件与校验值位于 `dist/`（见 `dist/SHA256SUMS`）。

## 1. 一分钟启动

**Windows**：双击 `start.bat`（或在终端运行 `kernpad.exe`），打开 `http://127.0.0.1:8080`，按安装向导填写站点名、管理员用户名、邮箱和密码（至少 8 位），可选写入示例内容。安装完成后在 `/admin` 登录。

**Linux / 服务器**：使用 `scripts/install.sh`（在线查看 `install.sh --help`）或直接运行发行二进制：

```bash
./kernpad -addr 127.0.0.1:8080 -config config.toml
```

首次访问 `/install` 完成初始化。停止 Windows 控制台窗口或按 `Ctrl+C`；数据默认保存在 `data/`。

- 后台入口：`/admin`（前台右上角用户图标也可进入）。
- 健康检查：`/healthz`；Prometheus 指标：`/metrics`（公网部署可按需在反向代理限制访问）。
- 命令行：`kernpad -version`、`kernpad -config <file>`、`kernpad -addr <host:port>`、`kernpad -migrate-db <file.kpjson>`。

## 2. 目录结构

```
start.bat                  Windows 快速启动
kernpad.exe / kernpad      Windows / Linux 发行二进制
config.example.toml        示例配置
cmd/kernpad/               启动入口
internal/
  server/ store/ db/       路由、处理逻辑、数据访问、数据库与迁移
  theme/ render/ landing/  主题引擎、前台渲染、五类落地页模板
  markdown/ media/ plugin/ Markdown、媒体处理、WASM 插件
  auth/ mailer/ backup/    认证、邮件、备份
  ai/ search/ storage/     本地/外部 AI、检索、对象存储
  update/ metrics/ installer/ ... 更新、指标、图形安装器
themes/                    内置主题（nova、lumen）
web/admin/                 管理后台源码；构建产物在 dist/
plugins/catalog/           内置示例插件与目录
assets/brand/              Logo、备案图标等品牌资源
deploy/                    Docker HA 的 Caddyfile 与证书说明
e2e/                       Playwright 浏览器冒烟与无障碍测试
dist/                      发布二进制、安装脚本与 SHA256SUMS
data/（运行后生成）        kernpad.db、media/、backups/、plugins/、settings.key
```

## 3. 内容工作流

- 后台「内容中心」支持 Markdown 编辑、右侧设置、草稿/待审/已发布/定时/回收站状态、自动草稿与版本冲突提示（HTTP 409）。
- 修订记录支持字级并排对比、任意版本比较、unified diff 导出、回滚与三方合并；保留数量与天数可配置。
- 文章支持定时发布（后台 worker 定时处理）、置顶/推荐、摘要、封面、SEO 字段、永久链接与 301、目录与阅读进度、自定义字段；页面支持层级与五类落地页模板。
- 批量操作按每 200 条顺序执行并汇总失败；导入支持 Markdown、CSV 与 WXR，逐条报告结果。
- 前台路由：`/`、`/posts/{slug}`、`/{slug}`、`/archives`、`/categories/{slug}`、`/tags/{slug}`、`/authors/{id}`、`/search?q=`、RSS、站点地图、robots.txt 与自定义 404。
- 审核工作台显示优先级、风险原因与建议审核人，可一键智能分派；开启自动分派后新提交内容会分配给最合适的审核人。工作流、驳回预设与 SLA 时长在设置/审核页配置。

## 4. 主题与外观

- 后台「外观」切换主题、设置配色/字体/版式与菜单；内置 Nova 与 Lumen，另有五类落地页模板。
- 主题变量与模板可在线编辑；支持导入/导出 zip、从市场安装、自动更新与回滚。自定义主题可放在 `themes/` 下覆盖对应文件。
- 站点设置可配置站点标题、Logo、页脚、ICP/公安备案号及默认备案图标；主题模板中提供 `dict` 等辅助函数。
- 后台提供浅色、深色与跟随系统主题；`prefers-reduced-motion` 下会禁用非必要动效，键盘可访问并保留跳转到主内容链接。

## 5. 媒体

后台「媒体」支持拖拽或多选上传 JPG/PNG/WebP/GIF/MP4/MP3/PDF 等文件。

- 图片上传后解码并重新编码（JPG 质量 88、PNG 保留透明），长边超过 2560 自动缩小并剥离 EXIF；GIF 保留动画。
- 自动生成 480px 缩略图（`.thumb.jpg`）和 1200×630 分享图（`.og.jpg`），支持 WebP 变体、裁剪、文字水印与 EXIF 清理。
- 列表显示引用次数，可查看引用内容并跳转编辑；被引用的文件不能直接删除（返回 409 与引用列表）。支持安全替换、文件夹、网格/列表视图与「仅看未引用」。
- 支持大文件分片与断点续传；对象存储（S3 兼容）预签名直传、私有桶代理与远端删除补偿队列。
- 媒体库支持批量选择、批量删除与批量优化为 WebP；视频可选使用系统 ffmpeg 转码，未安装时按原文件处理。

## 6. 插件与市场

- 内置示例徽章等插件；可在后台从 `.kpkg` 安装、启用、停用、升级、回滚或卸载自定义插件。
- 包结构：`manifest.yaml`、`plugin.wasm`，可选 `README.md`。示例 manifest：

```yaml
id: hello-badge
name: 示例徽章
version: 1.0.0
author: Kernpad
description: 在页脚注入一个徽章
entry: plugin.wasm
hooks:
  - slot.render
permissions: []
```

- Hook：`filter.content_html`（过滤正文 HTML）、`slot.render`（插槽 HTML）、`action.after_save` / `action.after_publish`（保存/发布后通知）。
- WASM 导出 `memory`、`kp_alloc(len)->ptr`、`kp_dispatch(hook,ptr,len)->ptr`，返回缓冲区前 4 字节为小端长度，其后为 UTF-8 JSON。每个调用有超时与内存上限，连续故障自动停用，插件 panic 或死循环不会拖垮站点。
- 市场来源支持本地目录、远程 HTTPS 目录与内置市场中心（自托管索引、上传、举报、下架、发布者、截图、结算记录）。外部市场源只允许 HTTPS，并拒绝内网/回环地址。
- 插件包支持 Ed25519 签名校验与依赖声明；插件、主题可在后台检查更新并自动升级/回滚（保留份数可配置）。

## 7. 备份、PITR 与恢复

- **整站备份**：默认生成 `kernpad-site-*.tar.gz`，包含数据库快照或逻辑导出、`media/`、`themes/`、`plugins/`、`settings.key` 与 `manifest.json`；设置 `ops.backup_passphrase` 后加密为 `.tar.gz.enc`。`ops.backup_site=0` 可改为仅数据库备份：SQLite 用 `*.db`，MySQL/PostgreSQL 用 `.kpjson`（gzip JSON，含驱动与结构版本）；设置口令后对应为 `.db.enc` / `.kpjson.enc`。
- **恢复**：整站包校验清单与路径、安全解压、保留旧目录为 `.before-restore-<时间>`，恢复前自动创建保护备份 `pre-restore-*.tar.gz`，可回滚。SQLite 既支持重启生效也支持运维页热恢复；MySQL/PostgreSQL 原地恢复并重启。旧数据库备份继续按原格式恢复；较旧结构版本的逻辑备份可在校验通过后迁移导入，较新版本备份会被拒绝。
- **恢复点与轮换**：后台按小时生成整站恢复点（份数与最长保留天数可调），支持在设置页轮换敏感设置加密密钥；旧备份自带随包 `.settings.key` 仍可解密。
- **PITR**：`ops.pitr_enabled=1` 时按间隔生成整站时间点快照；SQLite 额外启用原生 WAL 帧归档：基准快照 + 完整 WAL 帧 + 提交索引，后台以 `wal_autocheckpoint(0)` 捕获事务并只在提交边界回放，可在运维/自动化页预览或恢复到目标时间。WAL 归档可自动镜像到 `ops.backup_mirror/pitr/wal`，启用 `backup.remote` 时同步到 S3 备份桶。MySQL/PostgreSQL 提供定时快照的时间点恢复，不提供事务日志级回放。
- **增量与演练**：整站增量快照按 SHA-256 内容寻址复用对象（`data/backups/site-incremental`），可列出与恢复；备份演练记录历史并在失败时按配置发送 IM 告警。
- **灾备编排**：支持步骤式灾备任务（备份、校验、远端复制、目标健康检查、RPO 评估）、历史记录与失败/恢复 webhook。
- 备份文件都在 `data/backups/`；计划备份按配置的小时间隔执行并保留指定份数。跨库离线迁移使用 `kernpad -migrate-db <file.kpjson>`（需停机）；环境变量 `KERNPAD_SETTINGS_KEY` 不会写入备份包，使用时迁移后需配置同一密钥。
- 运维页还提供计划任务、审计日志、数据库体积、缓存清理、`PRAGMA optimize`、诊断与健康检查。

## 8. 可观测性与多实例

- `/metrics` 提供 Prometheus 文本指标：请求总量、延迟 P50/P95/P99、慢请求、数据库查询、慢查询、告警数、队列积压等；后台「运维」展示慢请求/慢查询、告警通道健康与 24 小时队列趋势。
- 慢请求/慢查询阈值可用环境变量 `KERNPAD_SLOW_REQUEST_MS`、`KERNPAD_SLOW_QUERY_MS` 调整。
- 多实例依赖共享数据库锁（`kp_locks` 租约与条件更新抢单）协调后台循环；可选 Redis 共享页面缓存/会话、Consul/HTTP 主节点选举、共享对象存储存放媒体。SQLite 只适合单写者部署。
- Docker Compose HA 参考编排（`docker-compose.ha.yml`、`deploy/Caddyfile.ha*`、`scripts/docker-ha-up.sh`）提供双 Kernpad 副本、MySQL、Redis、Meilisearch、RustFS(S3) 与 Caddy，支持真实域名 TLS 和逐副本滚动更新；升级前建议先备份并阅读部署文档。
- 自动更新在下载与替换二进制期间写入 `update.pending`；进程重启时发现中断的更新会清理临时文件，必要时从 `.bak` 恢复并记录 `update-state.json`。

## 9. 配置

复制 `config.example.toml` 为 `config.toml`，或直接用环境变量（优先级更高）：

| 配置 | 环境变量 | 默认 |
| --- | --- | --- |
| `addr`（`-addr` 可覆盖） | `KERNPAD_ADDR` | `:8080`（`start.bat` 与安装器固定为 `127.0.0.1:8080`） |
| `base_url` | `KERNPAD_BASE_URL` | `http://127.0.0.1:8080` |
| `data_dir` | `KERNPAD_DATA_DIR` | `data` |
| `db_path` | `KERNPAD_DB` | `data/kernpad.db` |
| `media_dir` | `KERNPAD_MEDIA_DIR` | `data/media` |
| `theme_dir` | `KERNPAD_THEME_DIR` | `themes` |
| `plugin_dir` | `KERNPAD_PLUGIN_DIR` | `data/plugins` |
| `backup_dir` | `KERNPAD_BACKUP_DIR` | `data/backups` |
| `env` | `KERNPAD_ENV` | `production` |
| `secret` | `KERNPAD_SECRET` | 空（首次启动生成） |
| `cookie_secure` | `KERNPAD_COOKIE_SECURE` | `false` |
| `log_level` | `KERNPAD_LOG_LEVEL` | `info` |

- 数据库驱动、连接串等键见 `config.example.toml` 与 `docs/API.md`；外部数据库支持 MySQL 8+、PostgreSQL。
- 局域网访问：`kernpad.exe -addr 0.0.0.0:8080`，并把 `base_url` 改为本机地址。
- 环境变量还可配置 Redis、Meilisearch、对象存储（`KERNPAD_STORAGE_*`，含内部访问地址与公开地址）等集成，详见 `.env.example` 与 `docs/API.md`。
- 生产反向代理后如依赖 `X-Forwarded-For`，请确保只由受信代理追加该头：Kernpad 仅在对端为回环或私网地址时信任代理头，并取最右一跳作为客户端 IP；WAF 在读取任何匿名页面缓存之前执行。

## 10. 开发与测试

需要 Go 1.24+（`go.mod` 指定 1.24.6 语言版本）、Node.js 20+ 与 pnpm。先确认 Go 工具链可用；若本机 GOROOT 指向不存在的目录，请设置正确的 `GOROOT` 与 `GOTOOLCHAIN=local`。

```powershell
# 单二进制（CGO 关闭）
go build -trimpath -ldflags "-s -w" -o kernpad.exe ./cmd/kernpad

# 全部 Go 测试与静态检查
go test ./...
go vet ./...

# 管理后台 SPA
cd web\admin
pnpm install
pnpm build

# 浏览器矩阵 + axe 无障碍（需先启动隔离的 Kernpad；详情见 e2e/playwright.config.js）
cd ..\..\e2e
npm install
npx playwright install chromium firefox webkit
npx playwright test

# 本地压测（Node，自带脚本）
node scripts\load-smoke.mjs --base http://127.0.0.1:8080 --duration 10 --concurrency 10
```

- 数据库迁移在 `internal/db/migrations/`，按文件名顺序执行并记录在 `kp_meta.schema_version`；MySQL/PostgreSQL 多副本启动时使用数据库 advisory lock 串行迁移。
- `internal/server` 的 Go 测试覆盖安装→登录→写稿→发布→前台→搜索→备份恢复、审核流、市场、PITR、AI 等链路；`e2e/` 用 Playwright 在 Chromium/Firefox/WebKit 跑冒烟与 axe WCAG 2.1 AA 检查。
- 数据规模与性能回归可用 `KERNPAD_SCALE_POSTS` 调整 `internal/server` 中的规模冒烟夹具；长稳压测可用 `scripts/load-smoke.mjs` 输出 JSON 报告与阈值退出码。

## 11. 已知边界

更完整的说明、未实现项与产品取舍见 [docs/REMAINING.md](docs/REMAINING.md)；这里只列部署前最常被问到的边界：

1. **SQLite 是单写者**；多实例请使用共享 MySQL/PostgreSQL、共享缓存/会话与对象存储/共享媒体目录。WAL PITR 仅适用于 SQLite，归档与镜像需自行配置到独立磁盘或对象存储；MySQL/PostgreSQL 的时间点恢复粒度为快照。
2. **热恢复/整站恢复不是零停机**：恢复期间可能短暂不可用，需保护备份与回滚；升级/恢复中断后的自愈能力依赖 `update.pending` 机制与保留的 `.bak`。
3. **Docker HA 需要自备域名、证书、外部存储与监控**：Compose 编排提供双副本滚动升级，但没有自动故障切换、跨主机存储复制或云负载均衡；证书可用 `deploy/certs/` 与 `KERNPAD_HA_DOMAIN` 配置真实域名 HTTPS。
4. **外部集成需自备凭据/服务**：SMTP、S3/RustFS/WebDAV、Meilisearch、Redis、KMS、OIDC/SAML/LDAP/SCIM、ffmpeg、ClamAV 等不随发行包提供或需要配置；未配置时相关能力不可用或按文档降级。
5. **市场中心是自托管能力**：不包含真实支付/自动打款、公共 SaaS 托管或主题截图自动生成；需要部署者自行运营。主题是模板 + 设置 schema，不提供可视化拖拽建站；不包含付费会员、多租户、原生 App、完整论坛/电商或云 WAF。
6. **AI 本地兜底是规则引擎**：不是通用大模型；接入外部兼容接口时费用、限流、隐私与内容质量取决于所配置的服务。
7. **未内置浏览器之外的桌面/移动原生客户端**；移动端按 375px 验收、320px 不横向溢出，但宽表格仍需横向滚动；UI 默认使用 Element Plus，后台包体较大。
8. **备份默认带 `settings.key`**（整站包内或单独文件），能读取该文件的人可以解密敏感设置；请妥善保护备份介质，或用口令加密并分开保存密钥。

## 12. 许可与品牌

按产品设计决策，代码计划采用 **Apache-2.0**；当前仓库尚未附带正式 `LICENSE` 文本，正式对外分发前请补充并做一次法务核对。Kernpad 名称、K 图标与渐变品牌作为商标独立保留，不随代码授权。

---

文档索引：[API 契约](docs/API.md) · [剩余边界](docs/REMAINING.md) · [发布说明](docs/RELEASE-v1.0.0.md) · [部署与运维](docs/DEPLOY.md)
