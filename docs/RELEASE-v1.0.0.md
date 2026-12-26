# Kernpad v1.0.0 发布说明

发布日期：2026-12-27

本版本是仓库清理与正式交付版本。产品功能覆盖前台主题、内容、媒体、审核、AI 写作助手、社区会员、备份与 SQLite WAL PITR、可观测性、多实例与 Docker 部署；本次同时统一版本口径、清理历史版本痕迹与过程材料、重写当前文档，并重新构建可复现的发布产物。

## 版本口径

- 当前版本统一为 **1.0.0**：`assets.go` 的 `Version`、`Makefile`、`Dockerfile` 构建参数、Compose 默认值、`.env.example`、安装脚本、部署脚本与 `versioninfo.json` 一致。
- 默认构建与 `-ldflags "-X kernpad.Version=1.0.0"` 构建一致；`kernpad -version` 输出 `Kernpad 1.0.0`，仍支持用 `-X kernpad.Version=<版本>` 覆盖。
- 版本比较统一使用带纪元的规则：旧纪元整体排在当前 1.x 之前，同一纪元内逐段数字比较（1.10.0 > 1.9.0）。`internal/update`、插件/主题自动更新与 `scripts/install.sh` 使用同一规则。早期纪元仅保留在兼容性代码、对应测试及说明中。
- 交付清理最初在本地完成；随后按用户要求提交并推送到私有仓库 `kernpad/kernpad` 的 `main` 分支。

## 本次完成

### 版本痕迹清理

- 删除仓库中的历史版本发布说明、旧版设计/演示/审查报告及效果图目录；当前 `docs/` 只保留 `API.md`、`DEPLOY.md`、`REMAINING.md` 与本发布说明。Git 历史未被改写。
- 清理 Go 源码、测试与前端文件中的版本后缀命名，同步更新类型、函数、组件与 CSS 类引用；新增测试仍通过全部回归。
- 迁移文件去掉版本后缀并改为语义命名，数据库迁移序号与执行顺序保持不变。
- README、API、DEPLOY 与 REMAINING 按当前版本重写/同步；旧版本介绍、历史验收记录与旧发布链接不再保留在当前文档。
- 清理 30 个一次性调试、旧环境专用或含生产地址/操作目标的脚本；继续使用/当前验证类脚本保留，删除 `loadtest.js` 重复压测实现。当前 `scripts/` 共 61 个文件，保留语法检查通过。
- 删除旧可执行文件、旧日志、构建产物、运行时数据目录与临时调试文件；重建 Windows、Linux amd64 与 Linux arm64 产物并刷新校验值。

### 功能基线

以下能力集成在默认二进制中，不依赖新增授权或外部 SaaS：内容/页面与修订、媒体处理与批量优化、主题与落地页、评论/会员/审核/智能分派、AI 写作助手（OpenAI 兼容接口 + 本地兜底 + 提示词模板/用量）、SQLite WAL PITR 与镜像、整站备份/恢复、可观测指标、多实例协作能力、Docker/Compose HA 参考编排。接口契约见 [API.md](API.md)，部署步骤见 [DEPLOY.md](DEPLOY.md)，尚未实现的边界见 [REMAINING.md](REMAINING.md)。

## 改动清单

- **版本源**：`assets.go`、`Makefile`、`Dockerfile`、`docker-compose.yml`、`docker-compose.ha.yml`、`.env.example`、`scripts/install.sh`、`scripts/docker-deploy.sh`、`versioninfo.json`。
- **清理**：移除旧发布说明、旧设计资料与效果图、旧迁移版本后缀、带版本后缀的 Go/前端文件名及其引用；重命名/精简脚本与调试产物。
- **文档**：`README.md`、`docs/API.md`、`docs/DEPLOY.md`、`docs/REMAINING.md`、`docs/RELEASE-v1.0.0.md`。
- **产物**：根目录 `kernpad.exe`、`kernpad-linux-amd64`，以及 `dist/` 下的 Linux amd64/arm64、Windows amd64、安装脚本、面板脚本与 `SHA256SUMS`。
- **CI**：`Go build & test` 作业在 `go vet` 前构建未入库的 `web/admin/dist` 管理端产物，修复洁净检出因嵌入目录缺失而失败的问题。

## 发布产物

`dist/` 目录（`dist/SHA256SUMS`）：

| 文件 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `install.sh` | 117,227 | `39934a6f0e56b2cfa767be984e4218950f840cc317830886f03686c5a07241cd` |
| `kernpad-linux-amd64` | 45,875,360 | `b843ca00306571fdfed59b7e58061414b6f3e582b62a049951b6b8a53c76dab2` |
| `kernpad-linux-arm64` | 43,712,672 | `35508c8e641796b1370a7d30829a896fecb8b5a4a95309cf012421eb8c88e8ec` |
| `kernpad-windows-amd64.exe` | 46,403,584 | `08f67bd55249cef8b693cf4ee68ec8494d750ff9e2305ac21716fae213ee30d0` |
| `panel-install.sh` | 14,911 | `ead9b90d0c289c0c730feb8053fcf52db437c23d240538b6292733b6fab74fc9` |

根目录的 `kernpad.exe` 与 `dist/kernpad-windows-amd64.exe`、根目录的 `kernpad-linux-amd64` 与 `dist/kernpad-linux-amd64` 哈希分别一致。`dist/SHA256SUMS` 五项经 `sha256sum -c` 全部通过。

## 验证结果

以下命令在 Windows 本机执行；Go 工具链使用系统 Go 1.24+，CGO 关闭：

| 命令/检查 | 结果 |
| --- | --- |
| `gofmt -l`（工作区 Go 文件） | 无输出 |
| `go test ./...` | 退出码 0，全部有测试的包通过；日志 `.tmp/test-v1.0.0-clean.log` |
| `go vet ./...` | 退出码 0 |
| `node node_modules/vite/bin/vite.js build`（`web/admin`） | 成功，1700+ 模块，产物写入 `web/admin/dist` |
| `node --check`（保留的 JS/MJS/CJS 脚本） | 全部通过 |
| `bash -n`（保留的 `.sh` 脚本，Git Bash） | 全部通过 |
| PowerShell 解析器（保留的 `.ps1`） | 全部通过 |
| `kernpad.exe -version` | `Kernpad 1.0.0` |
| ELF/MZ 检查 | amd64/arm64 为 ELF64（machine 62/183），Windows 为 PE MZ |
| `bash scripts/install.sh --version` | `Kernpad 安装脚本（installer 1.0.0）` |
| 安装脚本 `version_lt` | 9.0.0<1.0.0、旧纪元<1.0.0、1.10.0>1.9.0、2.0.0>1.99.0、1.0.0<1.0.1 通过 |
| Playwright 三浏览器 smoke + axe WCAG 自动检查 | 12 passed（Chromium / Firefox / WebKit 各 4 项），0 failed，0 skipped |
| 隔离实例 `/healthz` | `{"db":"ok","ffmpeg":true,"go":"go1.27.5","status":"ok","version":"1.0.0"}` |
| `node scripts/load-smoke.mjs --base … --duration 5 --concurrency 5` | 6,967 请求 / 5.01 秒，1,391.2 rps，0 服务端错误；p50 0.6ms、p95 10.8ms、p99 12.8ms；200×2,462、429×4,505（默认 WAF 限速生效） |

上述浏览器测试同时验证公共首页、文章/归档/搜索、登录页，后台工作台、内容中心、内容编辑、社区中心、生态中心、系统设置、运维页与个人中心可达，且在这些代表页面上无 axe serious/critical 违例。默认 WAF/速率限制在压测流量中返回 429 属于预期限流，不计为服务端错误。

## 已知边界与取舍

- 本机 Docker daemon 未启动，本次未本地重建镜像；`docker-compose.yml`、`docker-compose.ha.yml` 配置校验沿用上一轮记录，部署步骤见 [DEPLOY.md](DEPLOY.md)。
- 线上生产实例未在本轮升级或变更；仓库交付代码已按用户要求提交并推送到私有仓库。
- Windows 可执行文件使用 Go 1.27 构建时不再嵌入旧的 `.syso` PE 资源对象（其重定位格式不被当前链接器接受）；`versioninfo.json` 已保持产品/文件版本 1.0.0.0，可在兼容工具链上生成资源目标。这不影响运行与 `-version` 输出。
- 完整的产品边界（SQLite 单写者、SQLite WAL PITR 仅限 SQLite、HA 无自动故障切换、备份体量/恢复停机边界、未做的多租户/支付/原生 App 等）见 [REMAINING.md](REMAINING.md)。
