# Kernpad Admin API v1（后台 SPA 契约）

所有接口前缀 `/api/v1`，JSON 请求/响应（上传除外）。认证用 HttpOnly Cookie `kp_session`；
所有非 GET 请求必须带请求头 `X-CSRF-Token`（值来自 `/auth/login` 或 `/me` 返回的 `csrf`）。
错误统一返回 `{"error":{"code":"...","message":"中文提示"}}`，HTTP 状态码 400/401/403/404/409/422/429/500。
列表统一返回 `{"items":[...],"total":123,"page":1,"page_size":20}`。

## 认证与安装

- `POST /auth/login` body `{username,password,code?,challenge?}` → `{user, csrf}`
  - 账号开启 2FA 时首次返回 `{two_factor:true, challenge:"<一次性挑战>"}`（HTTP 200），前端拿到后带 `code + challenge` 再提交
  - 401 用户名或密码错误 / 动态码错误；429 登录失败次数过多（附 `retry_after` 秒）
- `POST /auth/logout` → `{ok:true}`
- `POST /auth/forgot` body `{username}` → `{ok:true}`（总是返回成功，避免枚举账号；邮件未配置时 503）
- `POST /auth/reset` body `{token,password}` → `{ok:true}`（令牌 30 分钟、单次；成功后吊销该用户全部会话）
- `GET /me` → `{user, csrf, permissions:["content:create",...], site:{title,tagline,url,installed}, version}`
  - 未登录 401。
- 认证方式二选一：`Cookie: kp_session`（后台 SPA，非 GET 需 `X-CSRF-Token`）或 `Authorization: Bearer kp_xxx`（脚本/外部工具，免 CSRF）。
- `GET /install/status` → `{installed:true|false}`
- `POST /install` body `{site_title, tagline, username, email, password, seed_demo:true}` → `{ok:true}`；已安装 409。
  安装成功后自动登录（Set-Cookie）。

用户对象 `user`：`{id, username, email, display_name, role, status, avatar_media_id, bio, created_at, last_login_at}`
角色：`super_admin|admin|editor|author|contributor|subscriber`

## 安全（2FA / 令牌 / Webhook）

- `GET /2fa`（别名 `/2fa/status`）→ `{enabled, recovery_codes_left}`
- `POST /2fa/setup` → `{secret, otpauth_url}`；`POST /2fa/enable` `{code}` → `{recovery_codes:["...."]}`（仅此一次）
- `POST /2fa/disable` `{code}` → `{ok:true}`
- `POST /2fa/recovery` `{code}` → `{ok:true}`（消耗一个恢复码关闭 2FA）
- `GET /tokens` → `{items:[{id,name,prefix,perms,last_used_at,expires_at,created_at}]}`
- `POST /tokens` `{name,perms:[],expires_at?}` → `{token:"kp_...", item}`（明文只返回一次；权限点不能超过创建者）
- `DELETE /tokens/{id}` → `{ok:true}`
- `GET /webhooks` → `{items:[{id,url,events,secret_masked,enabled,created_at}]}`
- `POST /webhooks` `{url,events:[],secret?,enabled?}` → webhook；`PUT /webhooks/{id}`、`DELETE /webhooks/{id}`
- `POST /webhooks/{id}/test` → `{ok,status_code,error?}`
- `GET /webhooks/{id}/deliveries` → `[{id,event,status,attempts,response_code,error,next_retry_at,created_at}]`（数组）

Webhook 请求头：`X-Kernpad-Event`、`X-Kernpad-Delivery`、`X-Kernpad-Signature: sha256=<hex>`（HMAC-SHA256(secret, 原始 JSON body)）。

## 仪表盘

`GET /dashboard` → `{counts:{posts,pages,drafts,scheduled,published,posts_published,trash,media,users,comments_pending,plugins},
recent:[content...], activity:[audit...], health:{db_size,media_size,uptime_seconds,version,go_version}}`

## 内容

内容对象：
```json
{"id":"01...","type":"post|page","slug":"hello","title":"标题","excerpt":"摘要",
 "content_raw":"# Markdown","content_html":"<h1>..</h1>","status":"draft|scheduled|published|archived|trash",
 "lang":"zh-CN","access":"public|members","custom_type":"","custom_fields":{},
 "version":3,"author_id":"01...","author_name":"张三","parent_id":"","sort_order":0,"template":"",
 "pinned":false,"featured":false,
 "cover_media_id":"","cover_url":"/media/xx.jpg","seo_title":"","seo_description":"","canonical_url":"",
 "scheduled_at":null,"published_at":"2026-01-01T00:00:00Z","created_at":"...","updated_at":"...",
 "categories":[taxonomy...],"tags":[taxonomy...]}
```
- `GET /content?type=post&status=published&q=&taxonomy=&page=1&size=20&sort=updated|created|published|title|oldest|pinned&trash=1`（`trash=1` 只返回回收站内容，忽略 `status`/`type` 过滤）
- `GET /content/summary` → `{posts,pages,trash,media,category,tag,series,taxonomy}` 当前用户可见的内容与媒体/分类数量（按权限裁剪，无草稿权限时只统计已发布内容）
- `POST /content` body `{type,title,slug?,content_raw,excerpt,lang?,access?,category_ids:[],tag_ids:[],cover_media_id,seo_title,seo_description,status?,scheduled_at?,template?,custom_type?,custom_fields?,pinned?,featured?}` → 内容；`lang` 默认 `zh-CN`，`access` 默认 `public`
- `GET /content/{id}`
- `PUT /content/{id}` body 同上 + `version`（必填）→ 内容；`lang`/`access` 非空时更新，版本冲突 409，返回 `{error:{code:"version_conflict",message},current:{...}}`
- `DELETE /content/{id}` → 放入回收站；`?purge=true` 永久删除（需 content:purge）
- `POST /content/bulk` body `{ids:[...],action:"publish|unpublish|trash|restore|delete|pin|unpin|feature|unfeature"}` → `{affected,failed:[{id,error}]}`（单次最多 200 条）
- `POST /content/{id}/publish` / `unpublish` / `restore`（回收站恢复）/ `schedule` body `{scheduled_at}`
- `GET /content/{id}/revisions` → `{items:[{id,version,title,author_name,change_summary,created_at}]}`
- `GET /content/{id}/revisions/{revID}` → revision（含 content_raw）
- `GET /content/{id}/revisions/{revID}/diff` → `{base_version,current_version,added,removed,lines:[{type:"same|add|del",text,old_no?,new_no?}]}`
- `GET /pages/templates` → `{items:[{id,name,description}]}`；页面 `template` 取 `""`（默认）或这些 id，非法值返回 `400 bad_template`
- `POST /content/{id}/revisions/{revID}/restore` → 新版本内容
- `GET /pages/tree` → `{items:[page...（含 children）]}`
- `POST /pages/{id}/move` body `{parent_id, sort_order}`

## 分类 / 标签 / 系列

`GET /taxonomy?kind=category|tag|series` → `{items:[{id,kind,name,slug,parent_id,description,sort_order,count}]}`
`POST /taxonomy` `{kind,name,slug?,parent_id,description}`；`PUT /taxonomy/{id}`；`DELETE /taxonomy/{id}`（删除后内容解除关联）

## 媒体

媒体对象 `{id,name,path,url,mime,size,width,height,sha256,alt,created_at}`
- `GET /media?q=&kind=image&unused=1&page=&size=` → `{items,total,refs:{mediaID:引用数}}`
- `GET /media/{id}` → `{media, references:[{content_id,title,type,slug,status}]}`
- `POST /media` multipart：`file`（必填，≤20MB）、`alt` → 媒体对象（服务端重编码、剥离元数据）
- `PUT /media/{id}` `{alt,name}`
- `DELETE /media/{id}`：被内容引用时返回 409，body `{error:{code:"media_in_use"},references:[...]}`；未被引用才删文件
- 引用关系在正文保存、封面设置时自动重建（`kp_media_refs`），服务启动时会对历史内容做一次回填。

## 评论

- `GET /comments?status=pending|approved|spam|trash|all&page=` → `{items:[{id,content_id,post_title,author,email,body,status,created_at}],total,...}`
- `POST /comments/{id}/status` `{status}`；`DELETE /comments/{id}`

## 用户

- `GET /users?q=` → `{items:[user...]}`
- `POST /users` `{username,email,display_name,password,role}` → user
- `PUT /users/{id}` `{email,display_name,role,status,bio}`
- `DELETE /users/{id}`
- `PUT /users/{id}/password` `{password}`（本人改密需 `old_password`）
- `PUT /profile` `{display_name,bio,email,avatar_media_id}`；`PUT /profile/password` `{old_password,password}`

## 设置 / 外观

- `GET /settings` → `{settings:{key:value...}, themes:[theme...], menus:{primary:[...],footer:[...]}}`
- `PUT /settings` `{settings:{key:value...}}`（只允许已知 key；白名单见后端）
- `GET /themes` → `{items:[{id,name,version,description,author,screenshot,settings:[{key,label,type,default,options}]}]}`
- `POST /themes/{id}/activate`
- `GET /menus` / `PUT /menus` `{primary:[{label,url}],footer:[{label,url}]}`

设置分组（后台按此分组渲染）：`site.* appearance.* seo.* beian.* footer.* comments.* mail.* security.* cache.* admin.* ops.* log.* acme.*`

新增 key：
- `theme.custom_css` / `theme.custom_js`：全站自定义代码；JS 以 CSP nonce 内联，最长 60000 字符。
- `security.ip_deny`：逗号或换行分隔的 IP/CIDR，全局拒绝。
- `security.ip_allow`：非空时仅限制 `/admin` 与 `/api`，其余路径不受影响。
- CSP 违规上报地址：`POST /api/v1/csp-report`（也接受 `/csp-report`，仅记录日志，返回 204）。

## 插件

- `GET /plugins` → `{items:[{id,name,version,description,author,enabled,status,last_error,hooks[],faults}]}`
- `POST /plugins/install` multipart `file=.kpkg` → plugin（SHA-256 完整性校验失败 422）
- `POST /plugins/{id}/enable` / `disable` / `DELETE /plugins/{id}`
- `GET /plugins/{id}/logs` → `{items:["..."]}`
- `GET /plugins/catalog` → `{items:[{id,name,version,description,author,downloads,verified,installed,installed_version,has_update,source:"official"}]}`
- `POST /plugins/catalog/{id}/install` → plugin（内置示例源，可离线安装）
- `POST /plugins/catalog/{id}/upgrade` — 无 body；下载市场包并升级。版本不更高 409 `version_not_newer`；未安装/无更新 422。成功：`{"plugin":{...},"from_version":"1.0.0"}`
- `GET /plugins/sources` / `PUT /plugins/sources` `{urls:[]}`（自定义源，SSRF 校验）

## 运维

- `GET /ops/health` → `{status:"ok",db:"ok",schema_version,uptime_seconds,go_version,os,arch,memory_mb,media_files,media_size,db_size}`
- `GET /ops/audit?q=&action=&page=` → 审计分页
- `GET /ops/audit/export?q=&action=` → CSV 下载（UTF-8 BOM，最多 5000 行）
- `GET /ops/jobs` → `{items:[job...]}`；`POST /ops/jobs` 创建（kind 限 `backup.create|search.reindex|content.publish`）；`POST /ops/jobs/{id}/run` 立即执行；`DELETE /ops/jobs/{id}`
- `POST /ops/backup` → `{file,size,created_at,encrypted}`。SQLite 产物为 `*.db` / `*.db.enc`；MySQL / PostgreSQL 产物为逻辑备份 `*.kpjson` / `*.kpjson.enc`（gzip JSON，含 driver 与 schema 校验）。设置 `ops.backup_passphrase` 后统一加密（AES-256-GCM + scrypt）；同时生成伴随密钥文件 `<备份文件>.settings.key`（32 字节），恢复时自动写回 `data/settings.key`
- `GET /ops/backups` → `{items:[{file,size,created_at,encrypted,site}]}`，包含 `.db`、`.db.enc`、`.kpjson`、`.kpjson.enc` 以及整站包 `.tar.gz` / `.tar.gz.enc`（`site=true`）
- `POST /ops/restore` `{file,passphrase?}`：SQLite 文件备份登记为待恢复（下次启动替换）；`.kpjson[.enc]` 校验 driver/schema 后**当场在事务里整库恢复**，返回 `{ok,applied,tables,rows}`
- `POST /content/import`（multipart：`file` 或 `files`）→ `{imported,skipped,errors:[]}`，errors 为逐条 `标题: 原因`
- `POST /ops/restore` `{file,passphrase?}` → `{ok:true}`（加密备份需口令；恢复后需重新登录；旧库留 `.before-restore`）
- `GET /ops/logs?lines=200` → `{items:["..."]}`；`log.rotate=1` 时按 `log.max_mb` 切割、保留 `log.keep` 份
- `GET /ops/db` → `{path,size,schema_version,tables:[{name,rows}]}`
- `POST /ops/optimize` → `{ok:true}`（VACUUM + ANALYZE）
- `POST /ops/cache/clear` → `{ok:true}`
- `POST /ops/acme/issue` `{domain,email}` → `{ok:true,not_after}`（HTTP-01；80 端口需可达，证书写入 `data/acme/`）


## 对象存储直传

需要 `media.manage` 权限。

- `POST /api/v1/media/presign`：body `{name,size,type}`，返回 `{url,method:"PUT",headers,key,public_url,expires}`。`storage.driver` 未设为 `s3` 或配置不完整时返回 400 `storage_not_configured`。
- `POST /api/v1/media/commit`：body `{key,name,type,size}`，登记已直传的对象，返回 201 媒体对象（`url` 为公开前缀 + key）。

## 邮件测试

- `POST /api/v1/settings/mail/test`：body `{to?}`；缺省发给当前账号。成功 `{ok:true,to}`，SMTP 失败返回 502 `mail_failed`（message 为真实错误）。

## 评论回信

- 设置项 `comments.visitor_mail`（默认 `1`）控制是否给访客发信；需要 `mail.enabled=1`。
- 审核通过：`PUT /api/v1/comments/{id}/status {"status":"approved"}` 会异步给评论者发「已通过」。
- 回复通过：同接口，若评论带 `parent_id`，改发给被回复者「XX 回复了你」。

## 评论后台回复

- `POST /api/v1/comments/{id}/reply`，JSON `{"body":"..."}`，权限 `comment:moderate`。
- 直接以 approved 发布，父级归到根评论；返回 `{"comment": {...}}`（201）。
- 触发被回复者的邮件通知（需配置 SMTP 与 `comments.visitor_mail`）。

## 私有桶代理

- 设置 `storage.private=1` 后，媒体 URL 变为 `/media/proxy/<key>`，访问 302 到 10 分钟预签名 GET。
- 模板使用 `cover_webp` / `cover_thumb` 字段；无变体时回退原图。

## 权限点

`content:create content:update:own content:update:any content:publish content:delete content:purge content:read:draft
user:manage settings:write theme:manage plugin:install plugin:manage audit:read media:manage backup:run
comment:moderate taxonomy:manage system:super`
前端用 `/me` 的 permissions 控制按钮显隐；后端始终二次校验。

## 评论回复与存储向导

- `GET /api/v1/comments/replies?page=1&size=30` — 回复列表 `{items,total}`（`parent_id` 非空）。
- `PUT /api/v1/comments/{id}/reply` — 编辑回复，JSON `{"body":"..."}`；仅作者或超管，非回复 403。
- `POST /api/v1/comments/{id}/withdraw` — 撤回回复（状态置 trash），权限同上。
- `GET /api/v1/ops/storage/guide` — 存储回源向导：`{mode,origin,notes,cache_rules,nginx,hint}`；只读建议，不写配置。
## 站点统计

- `GET /api/v1/stats/overview?days=14` — 权限 `stats:read`（编辑及以上）。
- 返回 `{days,views,uniques,today,series[],top[],refs[]}`；`series` 缺失日期补 0，`top` 只含内容页，`refs` 最多 8 条。
- 只统计前台 HTML 页面（首页/文章/独立页）；后台、API、静态资源不计。
- 访客去重标识 = `sha256(IP + "|" + UA)` 前 8 字节，按天重置；来源只记 Referer 的 host，同站记「本站」。
- 写入经 `StatsRecorder` 缓冲（每 3 秒或 64 条批量落库），队列满时丢弃，不阻塞页面。

## 媒体文件夹

- `GET /api/v1/media?folder=旅行&q=&page=1` — 按文件夹过滤；`folder` 为空表示全部。
- `GET /api/v1/media/folders` — `{items:[{name,count}]}`，只返回非空文件夹。
- `PUT /api/v1/media/{id}` body `{"folder":"旅行"}` 移动；`{"folder":""}` 移回根目录；不会清空 `alt`（字段缺省即不修改）。
- 文件夹扁平、无层级；最后一个文件移走后文件夹自动消失，没有“重命名文件夹”接口。

## 前台嵌套回复

- 页面链接 `/posts/<slug>?reply=<comment_id>#comment-form` 打开回复表单；表单含 `parent_id`。
- `POST /comment`（表单）新增可选 `parent_id`：父评论必须属于同一内容且 `status=approved`，否则静默按普通评论处理。
- 仍受 `comments.enabled`、`comments.captcha`、`comments.require_approval`、限流与 CSRF 约束。
- 审核通过后，若父评论作者留了邮箱且 `comments.visitor_mail=1`，异步发送「有人回复了你」邮件。

## 权限点（补充）

`stats:read`（编辑、管理员、超级管理员默认拥有）。

## 插件升级与回滚

- `GET /api/v1/plugins` 每项新增 `has_backup`（bool）、`backup_version`（string）与 `backup_versions`（string[]，最新在前，最多 3 个）。
- `POST /api/v1/plugins/upgrade` — multipart 字段 `file`，`.kpkg`；`manifest.id` 必须已安装，`version` 必须更高。
  成功 200：`{"plugin":{...},"from_version":"1.0.0","version":"1.0.1"}`。
  失败：409 `version_not_newer`、422 `signature_invalid` / `plugin_invalid`、400 `missing_file` / `bad_type`。
- `POST /api/v1/plugins/{id}/rollback` — 无 body；回滚到上一版本并消费备份。成功 200：`{"plugin":{...},"version":"1.0.0"}`；无备份 404 `no_backup`。
- 升级会生成 `<data>/plugins/<id>.bak`；升级写入失败自动换回旧文件。启用状态与 `installed_at` 保留，启用中的插件升级/回滚后自动加载。
- 回滚只保留一个回滚点；版本比较忽略 `-beta` 这类预发布后缀。
- 审计动作：`plugin.upgrade`、`plugin.rollback`。

## 主题在线编辑

- GET /api/v1/themes/{id}/files → {id, files:[{path,size,modified,editable}]}
- GET /api/v1/themes/{id}/file?path=templates/index.html → {path,content,size}
- PUT /api/v1/themes/{id}/file body {path,content}；坏模板/坏 YAML 422 	heme_file_invalid；超过 512 KB 413。
- POST /api/v1/themes/{id}/file/restore body {path}；空 path 等价整主题恢复。
- POST /api/v1/themes/{id}/reload 重新读取磁盘主题。
- GET /api/v1/themes/{id}/export 导出主题 zip（`application/zip`，文件名 `<id>-<version>.zip`，需 `theme:manage`）。
- POST /api/v1/themes/install `multipart/form-data` 字段 `file`。统一校验 20MB/60MB/1000 文件；同 id 409 `exists`，清单/模板/路径不合法 422 `bad_theme`，成功 200 `{installed,themes}`。
## 维护模式、发布日历、导入与补充接口

- `GET /roles` → `{roles,permissions,matrix}`；`PUT /roles` body `{matrix:{role:{perm:bool}}}`，落库 `auth.role_perms`。
- `GET /content/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD` → `{items:[{id,title,status,scheduled_at,slug}]}`（默认当月，跨度 ≤62 天）。
- `POST /content/{id}/preview-link` → `{url,expires_at}`；预览 URL 带 `token`，未发布内容可访问。
- `POST /content/{id}/approve` → 审核通过并发布。
- `POST /content/import/wxr`、`POST /content/import/csv`（multipart `file`）→ `{created,skipped,failed,errors}`。
- `GET /widgets` / `PUT /widgets` body `{widgets:[{id,type,title,body,links,limit}]}`。
- `GET /themes/market` → `{items:[{id,name,version,description,downloads,verified,installed,installed_version,has_update,backups}]}`；`POST /themes/market/{id}` 安装/升级（升级前自动备份）。
- `GET /themes/market/{id}/backups` → `{id,backups:[时间戳...]}`（最新在前）；`POST /themes/market/{id}/rollback` body `{backup?}` → `{ok,id,backup}`（无备份 404 `no_backup`）。
- `GET /ops/update/check` → `{current,latest,url,notes,sha256,available}`；`POST /ops/update/stage`、`POST /ops/update/apply`。`update.require_signature=1`（默认）时要求配置 `update.pubkey` 且清单地址为 HTTPS，否则 422 `update_trust_required`。
- `POST /ops/cdn/purge` body `{urls:["/path"]}`。
- 维护模式：设置 `site.maintenance=1`；前台与 `/api` 返回 503，`Retry-After: 120`。
## 远端演练、Webhook 记录、主题市场与视频转码

- `GET /api/v1/ops/backups/drill?key=<对象key>` — 远端备份恢复演练：下载、校验、返回与本地恢复预览一致的报告（driver/schema/tables/compatible），不写库。需对象存储已配置。
- `GET /api/v1/stats/overview?days=14` — 访问统计概览：`{days,views,uniques,today,series:[{day,views,uniques}],top:[{id,title,views}],refs:[{ref,views}]}`，days 取 1–90。
- `GET /api/v1/ops/webhook-deliveries?webhook_id=<id>&limit=50` — Webhook 投递记录：`{items:[{id,webhook_id,event,status,attempts,response_code,error,next_attempt_at,created_at}]}`。
- `GET /api/v1/themes/market` — 读取 `market.theme_index`（https 或本地路径），返回 `{index_url,items:[{id,name,version,author,description,download_url,sha256,installed,installed_version,has_update}]}`。
- `POST /api/v1/themes/market/{id}` — 下载并安装/升级市场主题；校验 sha256、zip 路径安全、主题 yaml；成功返回 `{installed,themes}`。
- 视频转码不是接口，由设置 `media.transcode=1` 驱动：上传视频后入队 `media.transcode`，结果可在 `GET /api/v1/ops/jobs` 查看。

### AI 助手

- `POST /api/v1/ai/assist` body `{action:"summary|titles|continue|polish",title,content}` → `{action,text}`。
- 未启用/缺配置 400 `ai_not_configured`；正文 >20000 字 400 `too_large`；每用户 20 次/小时，超限 429 `ai_rate_limited`；上游失败 502 `ai_failed`。
## 审核与权限

- GET /api/v1/content/review?limit=50&offset=0：待审列表（需要 content:approve）。
- POST /api/v1/content/{id}/submit-review：作者送审（content:submit 或编辑权限）。
- POST /api/v1/content/{id}/reject：驳回（content:approve，body {note}）。
- GET /api/v1/roles：角色/权限/矩阵；PUT /api/v1/roles（user:manage，body {matrix:{role:{perm:true}}}）。


## 审核流

### GET /api/v1/content/review
待审队列。参数 `q`（标题模糊）、`author`（作者 ID）、`limit`、`offset`。
返回 `items/total/limit/offset`，item 含 `content_id/title/slug/type/status/author_id/author_name/requested_by_name/requested_at/note`。

### POST /api/v1/content/review/approve
批量通过。body `{"ids":["..."]}`，单次最多 100 条；权限 `content:approve`。
返回 `{"approved":[...],"failed":[{"id":"...","error":"..."}]}`。

### POST /api/v1/content/{id}/submit-review
把草稿提交审核；开启 `workflow.enabled` 后，无 `content:approve` 权限的作者发布会自动进入队列。

### POST /api/v1/content/{id}/reject
驳回。body `{"note":"驳回意见"}`；状态回草稿，清队列，邮件通知作者（SMTP 可用时）。

### POST /api/v1/roles/reset
清空 `auth.role_perms` 并恢复内置默认矩阵；权限 `user:manage`。返回新矩阵。

### 审核队列参数

`GET /api/v1/content/review` 支持 `type=post|page`、`overdue=<小时>`（只返回 `requested_at` 早于该时长的条目）；
响应新增 `authors`（`[{id,name,count}]`），供后台作者下拉使用。

驳回 `POST /content/{id}/reject` 的 `note` 会写入一条修订快照（`change_summary = "审核驳回：<note>"`）。

## 统计报表

- `GET /api/v1/stats/report?days=30`：返回 `{summary,trend,top,sources}`。
- `GET /api/v1/stats/export?days=30`：返回 CSV 附件。

## 评论订阅

- `POST /comment/subscribe`（表单：content_id、email）：订阅新评论邮件。
- `GET /comment/unsubscribe?token=…`：退订并返回确认页。

## 主题预览

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/themes/{id}/preview` | theme:manage | 写入预览 Cookie，返回 `{ok,theme}` |
| GET | `/preview/exit` | 登录 | 清除预览 Cookie 并 302 回首页 |

预览 Cookie 为 HttpOnly，7 天有效；仅登录且拥有 `theme:manage` 时前台生效。

## 更新回滚与签名

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/ops/update/rollback` | settings:write | 用 `<exe>.bak` 替换并重启；需 `update.allow_apply=1`，无备份返回 404 no_backup |

设置项：`update.pubkey`（Base64 Ed25519 公钥，可选）。配置后 `latest.json` 必须带 `signature`：

```
signature = base64(ed25519_sign(priv, version + "\n" + sha256 + "\n" + size))
```

## WebDAV 备份

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/ops/backup/webdav/test` | settings:write | 用已保存的 WebDAV 配置执行 MKCOL + PROPFIND，返回 `{ok,url,status}`；失败 502 `webdav_failed` |

相关设置项：`backup.webdav_url`、`backup.webdav_dir`、`backup.webdav_user`、`backup.webdav_pass`。
手动备份 `POST /api/v1/ops/backup` 与自动备份在成功后自动上传，失败仅告警。

## 多语言与搜索分析

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/content/{id}/translate` | content:create | 创建翻译草稿；`publish=true` 且有权发布时直接发布 |
| GET | `/api/v1/content/{id}/translations` | content:read | 同组已发布译文 |
| GET | `/api/v1/stats/search?days=30` | stats:read | 热门/无结果搜索与按天聚合 |

公开路由：`/en/posts/{slug}`、`/manifest.webmanifest`、`/sw.js`、`/offline`。

## 段落对照与联想

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/content/{id}/segments` | 登录 | 返回原文/译文逐段对照 |
| POST | `/api/v1/content/{id}/segments/sync` | 登录 | body `{indexes:[0,2]}`，只覆盖勾选段落 |
| GET | `/api/v1/search/suggest?q=` | 公开 | 最多 8 条标题联想 |


## 市场评分

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/market/ratings?kind=plugin|theme` | 登录 | 平均分、人数与我的评分 |
| POST | `/api/v1/market/ratings` | 登录 | `{kind,target_id,score}`，同一用户覆盖 |


## 市场评分与更新记录

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| DELETE | `/api/v1/market/ratings?kind=&target_id=&user_id=` | user:manage | 删除单条评分 |
| GET | `/api/v1/plugins/updates` | 登录 | 最近 50 条自动更新记录 |

评分接口返回的 summary 增加 `distribution` 字段；评分限速为每 IP 5 秒 1 次、每分钟 10 次。


## 主题市场

- 市场清单来源优先级：设置 `market.theme_index` → `<data>/market/index.json`（内置）。
- 清单条目 `download_url` 支持 `https://…` 与 `builtin:<zip 文件名>`；后者从 `<data>/market/` 读取，离线可用。
- 安装仍执行 SHA-256 校验、路径穿越检查与 20 MB 上限。


## 评分明细

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/market/ratings/people?kind=&target_id=` | user:manage | 每条评分的用户、分数、时间 |

`DELETE /market/ratings` 现在允许删除自己的评分（本人），管理员可删任意评分。

## 自动更新演练

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/plugins/autoupdate/check` | plugin:manage | 只读列出可升级的已启用插件，返回 `{enabled,candidates,checked_plugins}` |

## 插件兼容性

目录条目可带 `requires`（如 `>=1.0.0`）。`GET /api/v1/plugins/autoupdate/check` 的候选项新增 `compatible` 与 `requires`；不兼容时自动更新会跳过并写 `plugin.autoupdate.skipped`。

## 立即执行自动更新

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/plugins/autoupdate/run` | plugin:manage | 同步跑一轮；`plugins.auto_update!=1` 返回 400；120s 超时；返回 `{ok,summary}` |

## 自动更新进度

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/plugins/autoupdate/run?async=1` | plugin:manage | 后台执行；运行中返回 409 |
| GET | `/api/v1/plugins/autoupdate/progress` | plugin:manage | `{running,total,done,current,results,error,started_at,finished_at}` |

## 自动更新进度 SSE

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/plugins/autoupdate/stream` | plugin:manage | `text/event-stream`，每 500ms 推 `autoState`，结束后关闭 |

## 自动更新结构化结果

- `autoState.results` 与任务 payload 的 `results` 为 `[{id,result,detail}]`；`result` ∈ upgraded/rolled_back/failed/skipped。
- 异步、同步、worker 三类入口共用进程内锁，忙时同步接口返回 409 `auto_update_running`。

## 远端备份与 WXR

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/ops/backups/remote` | backup:run | 列出对象存储中的备份 |
| POST | `/api/v1/ops/backups/remote/fetch` | backup:run | 下载远端备份到本地备份目录 |
| GET | `/api/v1/export/wxr` | settings:write | 导出 WXR 1.2 |

插件 `requires` 语法见 `internal/plugin/requires.go`。

## 永久链接与站点地图

- 设置 `seo.permalink_mode`：`slug`（默认）或 `id`。`id` 模式下 `GET /posts/{旧slug}` 返回 301。
- `/sitemap.xml`：文章 > 500 篇时返回 `<sitemapindex>`，否则返回 `<urlset>`。
- 分段：`/sitemap-posts.xml`、`/sitemap-pages.xml`、`/sitemap-taxonomy.xml`。

## 图片站点地图

有封面的文章会在 `/sitemap.xml` / `/sitemap-posts.xml` 中带上：

```xml
<url>
  <loc>https://example.com/posts/hello</loc>
  <image:image><image:loc>https://example.com/media/2026/12/xxx.png</image:loc></image:image>
</url>
```

命名空间 `xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"` 仅在存在图片时输出。

## 增量备份

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/ops/backups/remote/incremental` | backup:run | 本地备份后按 4 MiB 分片去重上传，写 manifest |
| GET | `/api/v1/ops/backups/remote/manifests` | backup:run | 列出远端 manifest |
| POST | `/api/v1/ops/backups/remote/manifest/fetch` | backup:run | 按 manifest 拉取分片、校验并落地本地 |

分片键：`<prefix>/chunks/<sha256>.bin`；清单键：`<prefix>/manifests/<id>.json`。

## 转化漏斗与通知测试

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/stats/funnel?days=30` | stats:read | 浏览/文章浏览/评论/评论转化率 |
| POST | `/api/v1/ops/notify/test` | backup:run | 向已配置 IM 通道发测试消息 |

任务类型新增：`storage.delete`（payload: `{key, attempt}`）、`backup.gc`、`backup.drill`。

## 审计锚定

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/ops/audit/anchor` | audit:read | 读取锚定并返回 state（none/ok/extended/diverged/broken） |
| POST | `/api/v1/ops/audit/anchor` | audit:read | 生成新锚定，body 可带 `note` |

## 公开表单与订阅

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET/POST/PUT/DELETE | `/api/v1/forms` | forms:manage | 表单管理 |
| POST | `/api/v1/forms/{slug}/submit` | 公开 | 提交（验证码开启时需 captcha_id/captcha_answer） |
| GET | `/forms` / `/forms/{slug}` | 公开 | 表单列表 / 填写页 |
| POST | `/api/v1/newsletter/subscribe` | 公开 | 订阅，返回确认链接（SMTP 配置时自动发邮件） |
| GET | `/api/v1/newsletter/confirm?token=` | 公开 | 确认订阅 |
| POST | `/api/v1/newsletter/broadcast` | newsletter:manage | 群发（segment=all/member/free，scheduled_at 定时） |
| POST | `/api/v1/ops/static-export` | ops:backup | 静态导出到 data/export |
| GET/POST | `/api/v1/content-types` | content:manage | 内容类型（自定义字段定义） |

## 自定义角色、内容查重与读者投稿

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/v1/roles` | user:manage | 新建/更新自定义角色 `{id?,name,description?,perms}` |
| DELETE | `/api/v1/roles/{id}` | user:manage | 删除自定义角色（内置拒绝，占用 409） |
| POST | `/api/v1/content/duplicates` | content:create | 查重 `{id?,title,content_raw}` → `{matches}` |
| POST | `/api/v1/reader/submissions` | 读者登录 | 提交投稿 `{title,content_raw}` |
| GET | `/api/v1/reader/submissions` | 读者登录 | 我的投稿列表 |
| GET | `/api/v1/reader/export` | 读者登录 | 导出我的数据 JSON |
| POST | `/api/v1/reader/delete` | 读者登录 | 注销账号 `{confirm:"DELETE"}` |
| GET | `/api/v1/submissions` | content:approve | 投稿列表（`status`、`page`、`size`） |
| POST | `/api/v1/submissions/{id}/approve` | content:approve | 通过并发布 |
| POST | `/api/v1/submissions/{id}/reject` | content:approve | 驳回 `{note}` |
| GET | `/privacy` | 公开 | 隐私政策页（`privacy.policy_markdown` 或默认） |

## 验证码、市场中心、分片上传与推送

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/v1/auth/captcha` | 公开 | 图形验证码 `{id,image}`（SVG data URI） |
| GET | `/api/v1/login/branding` | 公开 | 登录页品牌配置 |
| GET | `/api/v1/market/center/index.json` | 公开 | 内置市场中心插件索引（自托管） |
| GET | `/api/v1/market/center/themes.json` | 公开 | 内置市场中心主题索引（自托管） |
| GET | `/api/v1/market/center/files/{name}` | 公开 | 市场包下载 |
| GET | `/api/v1/market/center/entries` | 公开 | 上架条目（仅 active） |
| POST | `/api/v1/market/center/report` | 公开 | 举报 `{entry_id,reason,contact?}` |
| GET | `/api/v1/market/center/admin/entries` | settings:write | 管理全部条目 |
| POST/PUT/DELETE | `/api/v1/market/center/entries[/{id}]` | settings:write | 条目增改删 |
| GET | `/api/v1/market/center/reports` | settings:write | 举报列表 |
| POST | `/api/v1/market/center/reports/{id}/resolve` | settings:write | 处理举报 `{takedown,note?}` |
| GET/PUT | `/api/v1/mail/templates` | settings:write | 邮件模板读取/保存（扁平键 `comment.subject` 等） |
| POST | `/api/v1/ops/cache/prewarm` | settings:write | 预热页面缓存 |
| GET | `/api/v1/ops/cache/stats` | settings:write | 缓存统计 |
| POST | `/api/v1/media/upload-chunk` | media:manage | 上传分片（multipart：upload_id,index,total,chunk） |
| GET/DELETE | `/api/v1/media/upload/{id}` | media:manage | 续传状态 / 取消上传 |
| POST | `/api/v1/media/upload-complete` | media:manage | 合并分片入库 `{upload_id,filename,alt?}` |
| GET | `/api/v1/push/key` | 公开 | VAPID 公钥 |
| GET | `/api/v1/push/subscriptions` | 登录 | 我的推送订阅 |
| POST | `/api/v1/push/subscribe` | 登录 | 订阅 `{endpoint,p256dh,auth,user_agent?}` |
| DELETE/POST | `/api/v1/push/unsubscribe` | 登录 | 取消订阅 `{endpoint?或id?}` |
| POST | `/api/v1/push/test` | 登录 | 发送测试推送 |
| GET | `/api/v1/oauth/wechat/start` | 公开 | 微信 OAuth 登录入口（需配置 oauth.wechat_appid/secret） |

## 退信回调与邮件队列接口

- `POST /api/v1/mail/bounce/{token}?email=<email>`：退信/投诉回调（公开；`token` 必须等于 `mail.bounce_token`；成功返回 HTML，未匹配 404；会将对应邮箱标记为退信）。
- `POST /api/v1/reader/resend-verify` body `{email}`：重发邮箱验证/魔法登录邮件（公开；通用响应，避免枚举邮箱）。
- `GET /api/v1/reader/magic/verify?token=...`：邮箱验证与魔法登录共用（公开；浏览器重定向页面）。
- `GET /api/v1/ops/cache/stats`、`POST /api/v1/ops/cache/prewarm`：页面缓存统计/预热（settings:write）。
- `GET /api/v1/ops/mail-queue`、`POST /api/v1/ops/mail-queue/{id}/retry`、`DELETE /api/v1/ops/mail-queue/{id}`：邮件队列管理（settings:write）。
- `POST /api/v1/market/center/upload`：管理员上传 `.kpkg`/`.zip`/`.json`/图片到市场中心（settings:write；multipart 文件字段 `file`），返回文件名供条目 `file` 字段使用；该文件可通过 `GET /api/v1/market/center/files/{name}` 公开下载。
- 新增设置键：`mail.queue`、`mail.dkim_domain`、`mail.dkim_selector`、`mail.dkim_key`、`readers.verify_email`、`readers.captcha`、`security.captcha_login`、`cache.page_ttl`、`cache.gzip`。

## OIDC、Webmention 外发与点赞取消

- GET /api/v1/sso/status：企业 OIDC SSO 是否启用及按钮文案（公开）。
- GET /api/v1/sso/start：发起 OIDC 授权跳转（公开）。
- GET /api/v1/sso/callback：OIDC 回调，JWKS 校验 id_token 后建立后台会话（公开）。
- POST /api/v1/webmentions/send：手动排队外发 Webmention `{id?}`（为空则扫描全部已发布内容；管理员权限）。
- DELETE /api/v1/comment/{id}/like：取消当前 IP 对评论的点赞（公开；重复点赞幂等返回 liked=true）。
- 新增设置键：sso.enabled/sso.issuer/sso.client_id/sso.client_secret/sso.scopes/sso.button_label/sso.auto_create/sso.default_role/sso.allowed_domains；webmention.send_enabled、webmention.max_targets、mail.bounce_imap。
- 后台任务类型新增 webmention.send（payload {id,attempt}）。

## 修订、主题备份、设置与点赞限流

- `GET /api/v1/content/{id}/revisions/{revID}/diff`：修订逐行 diff，长文裁剪式 LCS。
- `GET /api/v1/themes/market/{id}/backups`、`POST /api/v1/themes/market/{id}/rollback`：主题备份列表与回滚（body `{backup?}`；无备份 404 `no_backup`）。
- 主题市场索引条目可带 `backups` 计数；后台开启 `theme.auto_update=1` 后每 6 小时带锁自动升级，`theme.auto_update_keep`（默认 3，最大 20）控制保留份数。
- 设置项：`content.revision_limit`（1–500，默认 50）、`content.revision_days`（1–3650，默认 90）、`theme.auto_update`（0/1）、`theme.auto_update_keep`（1–20）、`update.require_signature`（1 强制，0 关闭，默认 1）。敏感设置落盘为 `enc:v1:` 密文，读取接口返回明文（非 settings:write 用户掩码 `********`），保存掩码值不会覆盖。
- `POST /api/v1/comment/{id}/like` / `DELETE /api/v1/comment/{id}/like`：先按登录读者 ID、否则按 IP 哈希作为点赞主体键；重复点赞/取消同主体幂等，同主体限速（0.5/s，突发 30，超限 429 `rate_limited`）。
- 多实例：后台循环通过 `kp_locks` 数据库租约互斥；`ClaimJobs` 条件 UPDATE 原子抢单；容器内备份恢复退出进程交由容器重启策略，自更新原子替换二进制。
- 跨数据库迁移 CLI（非 API）：`kernpad -migrate-db <backup.kpjson[.gz]>` 导入到当前数据库配置后退出；备份结构版本不得高于当前版本、目标表齐全；旧结构按目标列映射导入，新增列取默认值并清理新增表；普通 `RestoreFrom` 仍拒绝跨驱动。整站备份、逻辑备份与 SQLite `.db` 文件恢复也支持符合版本条件的跨驱动自动转换；逻辑备份/恢复跳过 SQLite `kp_search_fts*` 虚表/影子表。

## 整站备份、恢复预览与 Meilisearch

- 整站备份：设置 `ops.backup_site`（默认 `1`）后，`POST /api/v1/ops/backup` 生成 `kernpad-site-<时间>.tar.gz`（配置 `ops.backup_passphrase` 且 `ops.backup_encrypt != "0"` 时为 `.tar.gz.enc`）；包含 `manifest.json`（version/app_version/driver/schema_version/db_file/db_bytes/settings_key 标记）、`database/`、`media/`、`themes/`、`plugins/`，并在包内附带 `settings.key`。镜像与对象存储上传行为与旧备份一致。
- `GET /api/v1/ops/backups` 返回项新增 `site: bool`；`POST /api/v1/ops/restore` 支持 `.tar.gz` / `.tar.gz.enc` 整站恢复：安全解压到 staging，旧 `media`/`themes`/`plugins` 保留为 `.before-restore-<时间>`，写回 `settings.key`；数据库恢复采用单事务原地热恢复（SQLite 快照先转换逻辑 dump），恢复后调用 `ReloadSettings` 并刷新主题/插件/缓存，不再写 `restore.pending`、不重启服务，响应 `hot:true`、`restart:false`。
- 备份预览 `GET /api/v1/ops/backups/preview?file=<name>` 支持整站包，返回 `type: "site-bundle"`、`compatible` 与 `site` 摘要（manifest、db_bytes、media/themes/plugins 文件数等）；恢复演练 `POST /api/v1/ops/backups/drill?key=` 同样经过整站预览。
- Meilisearch：`GET /api/v1/search/meili/status`（返回 configured/enabled/index/ok/documents）、`POST /api/v1/search/meili/test`（测试连接）、`POST /api/v1/search/meili/reindex`（分页重建已发布文档并删除陈旧文档）——均需 `settings:write`。
- 设置项新增：`search.meili_host`、`search.meili_key`（敏感值加密）、`search.meili_index`（默认 `kernpad`，仅保留字母数字`-`/`_`，最长 64）、`search.meili_auto`（默认 `1`）；`ops.backup_site`（默认 `1`）。
- 内容同步行为：仅 `published` 内容写入/保留在索引；状态变为定时发布/草稿/回收站、批量下线/删除、永久删除会从索引删除；创建、更新、状态变更、批量操作、版本回滚、页面移动、定时发布完成后异步同步；同步失败或未配置 Meili 时前台搜索回退本地引擎。

## 恢复状态、恢复点与密钥轮换

- 恢复状态与回滚：`GET /api/v1/ops/restore/status` 返回 `{last:{source,protect,status,message,updated_at},pending,protect_dir,restore_points}`；`POST /api/v1/ops/restore/rollback` 恢复到最近一次恢复前保护备份 `pre-restore-*.tar.gz` 并重启；恢复启动前对候选 SQLite 库执行 `kp_meta` + `PRAGMA quick_check` 只读校验，失败则保留当前库并将候选隔离为 `*.failed-*`。
- 恢复点：`GET /api/v1/ops/restore-points`、`POST /api/v1/ops/restore-points`、`DELETE /api/v1/ops/restore-points/{file}`、`POST /api/v1/ops/restore-points/cleanup`；恢复点文件存放在 `data/backups/restore-points/`，通过 `POST /api/v1/ops/restore` 的 `file: "restore-points/<name>"` 恢复。设置项：`ops.restore_points_enabled`（默认 `1`）、`ops.restore_points_interval_minutes`（默认 `60`）、`ops.restore_points_keep`（默认 `24`）、`ops.restore_points_keep_days`（默认 `30`）。
- 设置密钥轮换：`POST /api/v1/ops/settings/rotate-key` 重新加密所有敏感设置并原子替换 `data/settings.key`，返回 `{ok,rotated,message}`；使用 `KERNPAD_SETTINGS_KEY` 时返回 400 `env_key`。
- 共享页面缓存：设置 `cache.shared=1` 后页面缓存写入 `kp_page_cache`（迁移 0027），多实例共享失效 epoch；清缓存与内容变更同时提升 epoch；过期/旧 epoch 条目由后台任务每 5 分钟清理。
- 评论点赞：设置 `comments.like_require_login=1` 时匿名点赞返回 401 `login_required`（需读者登录），登录读者按读者主体计数；默认 `0`。

## PITR 时间点快照、增量备份、演练与 KMS

- PITR 时间点快照：`GET /api/v1/ops/pitr` 返回 `{items,enabled,last,last_file,seconds_enabled,seconds_interval_seconds,seconds_keep,seconds_keep_minutes,seconds_last,seconds:[{file,size,created_at}]}`；`POST /api/v1/ops/pitr/run` 立即生成整站格式快照 `pitr-<时间>.tar.gz`（写入 `data/backups/pitr/`），设置项 `ops.pitr_enabled`（默认 `1`）、`ops.pitr_interval_minutes`（默认 `15`）、`ops.pitr_keep`（默认 `96`）、`ops.pitr_keep_days`（默认 `7`）；SQLite 额外生成秒级数据库快照（`data/backups/pitr/seconds/pitr-second-<时间>.db`），设置项 `ops.pitr_second_enabled`（默认 `1`）、`ops.pitr_second_interval_seconds`（1–60，默认 `1`）、`ops.pitr_second_keep`（5–3600，默认 `90`）、`ops.pitr_second_keep_minutes`（1–1440，默认 `5`）；通过 `POST /api/v1/ops/restore` 的 `file: "pitr/<文件名>"` 或 `file: "pitr/seconds/<文件名>"` 热恢复，不再整站自动重启。
- 整站增量备份：`GET /api/v1/ops/site-incremental` 返回快照清单；`POST /api/v1/ops/site-incremental/run` 生成 `inc-<时间>-<后缀>` 快照（数据库、`media/`、`themes/`、`plugins/`、`settings.key` 按 SHA-256 内容寻址复用对象，清单在 `data/backups/site-incremental/manifests/`）；`POST /api/v1/ops/site-incremental/restore` 请求体 `{snapshot:"inc-...",passphrase?,skip_protect?}`，材质化为整站包后走统一恢复与保护备份流程。设置项 `ops.incremental_site_enabled`（默认 `0`）、`ops.incremental_site_interval_hours`（默认 `24`）、`ops.incremental_site_keep`（默认 `14`）。
- 演练历史与告警：`GET /api/v1/ops/drill-runs` 返回最近演练记录与最后状态；`POST /api/v1/ops/drill/run` 立即执行一次备份演练并记录 `kp_drill_runs`；失败且 `ops.drill_alert_fail=1` 时发送 IM 告警。
- KMS：`GET /api/v1/ops/kms/status`（需 `settings:write`）、`POST /api/v1/ops/kms/enable`（`{url,token,key_id}`）、`POST /api/v1/ops/kms/disable`；启用后 `data/kms.json` 保存 KMS 包裹的 32 字节设置主密钥，设置项 `security.kms_enabled/url/token/key_id`；密钥轮换会同步用 KMS 重新包裹并提升 `KeyVersion`。
- Redis 缓存（可选）：`GET /api/v1/ops/redis/status`、`POST /api/v1/ops/redis/test`（需 `settings:write`）；设置项 `cache.backend=redis`、`cache.redis_addr/password/db/tls/prefix`、`session.backend=redis`；页面缓存以 DB epoch 组合键失效，Redis 不可用时自动回退本地/数据库缓存。
- Meilisearch 同义词：新增设置 `search.meili_synonyms`（每行逗号分隔一组同义词，`#` 开头为注释）；`meiliEnsureIndex` 在设置索引时写入 `synonyms`。

## 外部调度、SCIM、市场审核与 Redis Sentinel

- 外部调度：`POST /api/v1/cron/{task}`（公开路由，需请求头 `X-Kernpad-Cron-Token`；设置 `ops.scheduler_token`，默认空=关闭返回 403 `cron_disabled`，令牌不匹配 401 `cron_unauthorized`）。任务：`backup`、`pitr`、`incremental`、`drill`、`restore-point`、`cache-cleanup`。
- SCIM 2.0（前缀 `/api/v1/scim/v2`，需 `Authorization: Bearer <sso.scim_token>`，`sso.scim_enabled=1`）：`GET/POST /Users`、`GET/PUT/PATCH/DELETE /Users/{id}`、`GET/POST /Groups`、`GET/PUT/PATCH/DELETE /Groups/{id}`、`GET /ServiceProviderConfig`。支持 userName/emails 过滤、PATCH `active`/显示名/邮箱；禁用的 SCIM 用户不能登录。
- 市场中心审核：`GET /api/v1/market/center/admin/review` 返回待审条目；`POST /api/v1/market/center/entries/{id}/submit` 将条目设为 `pending`；`POST /api/v1/market/center/entries/{id}/review` 请求体 `{approve:bool, note?:string}` 将状态改为 `active`/`rejected`（均需 `settings:write`）。公开列表仅返回 `active` 条目。
- 整站对象存储媒体备份：设置 `ops.backup_s3_media=1` 后，整站包 `POST /api/v1/ops/backup` 将 `storage.path_prefix` 下的对象写入包内 `s3-media/<key>` 并在 manifest 记录 `s3_media_files`；恢复时自动上传回当前对象存储；默认单对象 100MB、50000 个对象、总量 32GB 上限（由 `ops.backup_media_max_file_mb` / `ops.backup_media_max_objects` / `ops.backup_media_max_total_gb` 配置）。
- Redis Sentinel/Cluster：设置 `cache.redis_mode`（standalone/sentinel/cluster）、`cache.redis_master_name`、`cache.redis_sentinels`（逗号分隔 host:port）；`GET /api/v1/ops/redis/status` 返回 mode/master_name/sentinels 数量。Redis 缓存实现订阅失效频道发布页面/会话缓存清理通知。
- LDAP 认证设置：`security.ldap_enabled/url/base_dn/bind_dn/bind_password/user_filter/auto_create/default_role/tls_insecure`；本地登录失败后回退 LDAP；`bind_password` 按敏感设置加密。
- 强制两步验证：`security.require_2fa`（off/admins/all，默认 off）；未满足策略的用户本地登录返回 403 `2fa_required`。

## 修订对比、恢复码与中文检索

- 修订对比：`GET /api/v1/content/{id}/revisions/compare?from=<revID|current>&to=<revID|current>`（需编辑权限）返回 `{from,to,from_version,to_version,title_changed,lines,side_by_side,unified,added,removed,word_added,word_removed}`；`side_by_side` 每行含 `type`（`same/add/del/modified`）、`old_segments/new_segments`（`op: same/add/del`）。加 `format=patch` 返回 `text/plain` 的 unified `.diff` 附件。
- 自更新多公钥：设置项 `update.pubkey`、`update.prev_pubkey`、`update.pubkeys`（支持逗号/分号/空白分隔多个 Ed25519 公钥）；`check/stage/apply` 在 `update.require_signature=1` 时仍有至少一个公钥并用任一公钥验签通过即可。
- 两步验证恢复码：`POST /api/v1/2fa/recovery/regenerate`（需登录）请求体 `{password, code}`；`code` 可为当前 6 位 TOTP 动态码或旧恢复码之一；返回 `{enabled,recovery_codes,count,message}`，旧码全部失效。
- 检索索引：迁移 0029 新增 `kp_search_tokens(content_id, token)`；内容创建/更新/删除/批量/重建索引时同步刷新；本地 CJK 查询优先走 token 倒排表，FTS/原生全文无命中回退 bigram LIKE。
- 多语言：`site.language` 新增 `zh-TW`、`ja-JP`、`ko-KR`（以及 `en-US`/`zh-CN`）；前台 chrome 文案字典新增繁体中文/日文/韩文。

## 可观测性、补偿队列、市场发布者与检索向导

- 可观测性：`GET /api/v1/ops/observability` 返回 `{services, alerts, job_counts, compensation_counts, restore, last_backup_age_seconds, ...}`；`POST /api/v1/ops/observability/alerts/test` 发送测试告警（均需 `settings:write`）。
- 可靠性：`GET /api/v1/ops/reliability` 返回 `{restore, before_restore_dirs, stale_part_files, compensation_counts, backup_dir}`；`POST /api/v1/ops/reliability/self-heal` 清理 24 小时前的 `.part-`/`.drill-` 临时文件（需 `backup:run`）。
- 补偿队列：`GET /api/v1/ops/compensation?status=&limit=` 返回 `{items,counts}`；`POST /api/v1/ops/compensation/{id}/retry` 重置为待重试；`DELETE /api/v1/ops/compensation/{id}` 删除（需 `backup:run`）；任务类型 `backup.remote`、`backup.webdav`、`storage.delete`。
- 审计合规：`GET /api/v1/ops/audit/compliance?days=30&from=&to=&download=1` 返回 `{generated_at,version,base_url,from,to,days,total,by_action,by_user,chain,entries}`（需 `audit:read`）。
- 市场发布者：`GET/POST /api/v1/market/center/admin/publishers`、`PUT/DELETE .../publishers/{id}`、`POST .../publishers/{id}/verify`；`GET/POST .../admin/entries/{id}/meta`（`publisher_id`、`screenshot_url`、`verified_at`）；公开 `GET /api/v1/market/center/entries/{id}/screenshot.svg`（需 `settings:write`，公开截图除外）。
- 检索向导：`GET /api/v1/ops/search-wizard`、`POST /api/v1/ops/search-wizard/apply`（`{host,key,index,timeout,auto,apply,reindex}`）、`GET /ops/search-wizard/guide`（需 `settings:write`）。新增设置 `search.meili_timeout` 与 `ops.alert_job_failed`、`ops.alert_compensation_backlog`、`ops.alert_im`。

## Leader 选举、WAF、三方合并与市场账单

- Leader 选举：`GET /api/v1/ops/leader`（需 `settings:write`）返回 `{enabled,instance,is_leader,backend,ttl_seconds,last_seen,...}`；设置项 `leader.backend`（`none`/`consul`/`http`）、`leader.url`、`leader.key`、`leader.token`、`leader.ttl_seconds`。非主节点跳过后台循环；不配置时行为同单实例。
- WAF 与限流：设置项 `security.waf_enabled`（默认 1，开启应用层 WAF 与限速）、`security.rate_limit_rpm`（默认 240，0 表示关闭限速）、`security.waf_ban_minutes`（默认 10）。命中常见 SQL 注入/XSS/路径穿越/命令注入特征返回 403 并封禁 IP，超 RPM 返回 429；`super_admin`/`admin` 不受封禁与限流影响。
- 修订三方合并：`POST /api/v1/content/{id}/revisions/merge`，请求体 `{base,ours,theirs,apply?}`（版本 ID 或 `current`）；返回 `{merged,conflicts,auto,applied,...}`。无冲突时 `auto=true`；有冲突时 `conflicts` 为基准行区间与两侧内容列表，合并文本带 `<<<<<<< / ======= / >>>>>>>` 标记；`apply=true` 且无冲突时保存为新版本。
- 主题国际化检查：`GET /api/v1/themes/{id}/i18n-check`（需 `theme:manage`）返回硬编码 CJK 文案数量与文件/行号列表。
- 中文检索：`GET /api/v1/ops/search/chinese-index`、`POST /api/v1/ops/search/chinese-index`（请求体 `{rebuild:true}`，需 `settings:write`）返回/重建 `kp_search_tokens` 倒排索引状态；`GET /api/v1/search/config` 返回 `{mysql_ngram,pg_trgm}`；设置 `search.mysql_ngram`、`search.pg_trgm` 启用可移植 token 索引路径。
- 市场截图：`POST /api/v1/market/center/admin/entries/{id}/screenshot`（multipart `file`，jpg/png/webp/gif，≤2MB，需 `settings:write`）保存到 `data/market-screenshots/` 并返回 `{ok,screenshot_url,size,mime}`；公开读取 `GET /api/v1/market/center/entries/{id}/screenshot`；无图时回退 SVG 占位。
- 市场账单：`GET /api/v1/market/center/admin/payouts?status=&publisher_id=`、`POST /api/v1/market/center/admin/payouts`（`{entry_id,publisher_id,period,gross_cents,fee_cents,net_cents,currency,note}`）、`POST /api/v1/market/center/admin/payouts/{id}/settle`、`DELETE /api/v1/market/center/admin/payouts/{id}`；已结算记录删除返回 409（均需 `settings:write`）。

## 灾备编排、SAML SP、中文词典与账单对账

- PITR 按目标时间恢复：`POST /api/v1/ops/pitr/restore`（需 `backup:run`），请求体 `{time, passphrase?, skip_protect?}`；`time` 支持 RFC3339 / RFC3339Nano / `YYYY-MM-DD HH:MM:SS`。优先在 `data/backups/pitr/seconds/` 选择创建时间不晚于目标时间的最新 SQLite 秒级数据库快照，否则在 `data/backups/pitr/` 选择时间不晚于目标时间的最新整站快照；两者均走单事务热恢复（`selected_type` 返回 `second` 或 `bundle`）；响应 `{ok,selected,selected_at,selected_type,target,record,restore,message}`；记录写入 `data/pitr.restore.json`。
- 多实例容器环境变量：`KERNPAD_REDIS_ADDR/PASSWORD/DB` 启动时写入 `cache.shared=1`、`cache.backend=redis` 与 Redis 连接设置；`KERNPAD_MEILI_HOST/KEY/INDEX` 写入 Meilisearch 搜索设置（未设置环境变量时保留后台设置）。
- 灾备编排：设置项 `dr.enabled`（默认 0）、`dr.target_name`、`dr.target_url`、`dr.rpo_minutes`（默认 1440）、`dr.schedule_hours`（默认 6）、`dr.alert_fail`（默认 1）、`dr.history` 等；`GET /api/v1/ops/dr`（需 `backup:run`）返回 `{enabled,target_name,target_url,rpo_minutes,schedule_hours,alert_fail,last_run,last_status,last_message,last_rto_ms,last_rpo_ok,rpo_ok,latest_backup,backup_count,pitr_enabled,pitr_last,history}`；`POST /api/v1/ops/dr/run` 手动执行编排，返回 `{ok,run}`；步骤为 `backup.create -> backup.verify -> backup.replicate -> target_health -> rpo_check`，`target_health` 访问 `dr.target_url/healthz`，失败且 `dr.alert_fail=1` 时 IM 告警。
- SAML 2.0 SP：设置项 `saml.enabled`、`saml.idp_entity_id`、`saml.idp_sso_url`、`saml.idp_cert`、`saml.sp_entity_id`、`saml.acs_url`、`saml.email_attr`、`saml.name_attr`、`saml.username_attr`、`saml.auto_create`、`saml.default_role`、`saml.allowed_domains`、`saml.button_label`、`saml.allow_idp_initiated`、`saml.clock_skew_seconds`（默认 180）。公开接口：`GET /api/v1/sso/saml/status` 返回 `{enabled,label,sp_entity_id,acs_url,metadata_url,...}`；`GET /api/v1/sso/saml/metadata` 返回 SP Metadata XML；`GET /api/v1/sso/saml/start` 302 跳转 IdP（未启用 400）；`POST /api/v1/sso/saml/acs` 接收表单 `SAMLResponse`/`RelayState`，校验 IdP 证书签名、Audience/Destination/InResponseTo/时间窗口，成功建立普通会话；`saml.auto_create=1` 时按 `email/name/preferred_username` 自动建号并赋予 `saml.default_role`。
- 中文自定义词典：设置项 `search.cjk_dict`（逗号/换行/空格分隔）；`POST /api/v1/ops/search/chinese-index` 重建后生效。
- 对象存储媒体流式备份上限：`ops.backup_media_max_file_mb`（默认 100）、`ops.backup_media_max_objects`（默认 50000）、`ops.backup_media_max_total_gb`（默认 32）；超限时整站备份返回明确错误；`storage.OpenObject` 为流式读取。
- 市场账单 CSV/对账：`GET /api/v1/market/center/admin/payouts/export.csv?status=&period=&publisher_id=` 返回 `text/csv`（UTF-8，表头含 `id,entry_id,publisher_id,period,gross_cents,fee_cents,net_cents,currency,status,note,settled_at,created_at`）；`GET /api/v1/market/center/admin/payouts/reconcile?period=&publisher_id=` 返回 `{checked,anomalies,groups,total_gross_cents,total_fee_cents,total_net_cents}`；校验 `net=gross-fee`、负值、结算时间一致性、空周期。

## 预览链接、协作批注、AI 批量任务与图片编辑

- 预览链接有效期：`POST /api/v1/content/{id}/preview-link` 请求体 `{days}`（可选，1–90 天，默认 7，超过 90 自动截断为 90）；响应新增 `expires_in`（秒）与 `expires_in_days`，原有 `url` 与 `expires_at` 不变。
- 协作批注：`GET /api/v1/content/{id}/notes`（内容编辑者或 `content:approve` 权限）返回 `{items,total}`；`POST /api/v1/content/{id}/notes`（body `{body}`，1–2000 字，需编辑权限）返回 201 批注对象，并向作者与正文中 `@用户名` 的成员发送站内通知；`DELETE /api/v1/content/notes/{id}` 删除批注（本人或 `content:update:any`）。批注仅后台可见，不进入前台文章。
- 审核工作流可视化编辑器：复用 `GET /workflow` / `PUT /workflow`（`workflow.steps` 为多级步骤数组，每步含审核人 ID/角色与 SLA 小时数）；后台系统中心「审核流程」标签提供步骤增删排序、用户/角色选择、SLA 设置与 JSON 预览。
- AI 批量后台任务：`POST /api/v1/content/ai-jobs`（body `{ids,action}`，`action=summary|seo_description|cover|all`，单次最多 50 条，需 `content:create`）返回 202 `{job,budget}`；额度由设置 `ai.budget_items` 按月统计（0 表示不限制），超限返回 429 `ai_budget_exceeded`。`GET /api/v1/content/ai-jobs` 返回最近 200 个任务（含 `action/progress/status/attempts/error`）与 `budget{limit,used}`；`POST /api/v1/content/ai-jobs/{id}/cancel` 取消排队任务；`POST /api/v1/content/ai-jobs/{id}/retry` 重新排队失败/完成任务。任务完成写入站内通知，并保留原有同步接口 `POST /content/ai-batch`。
- 图片在线编辑：媒体库图片可打开裁剪/水印编辑器（比例裁剪、文字水印、JPEG/PNG/WebP 输出），结果通过 `POST /api/v1/media`（或对象存储直传）保存为新媒体文件，不覆盖原图。

## AI 提示词与用量、智能分派、批量会员与媒体

- AI 提示词与用量：`GET /api/v1/ai/prompts` 返回 `{items:[{id,name,scene,system_prompt,user_prompt,builtin,updated_at}]}`；`POST /api/v1/ai/prompts`（`settings:write`，body `{name,scene,system_prompt,user_prompt}`）保存自定义模板，场景支持 `summary/titles/seo_description/polish`；`DELETE /api/v1/ai/prompts/{id}`（`settings:write`）只能删除自定义模板，内置模板返回错误；`POST /api/v1/ai/test` 测试模型连接；`GET /api/v1/ai/status` 返回引擎状态/本月调用/Tokens/费用；`GET /api/v1/ai/usage?days=30`（`stats:read`）返回 `{items:[{day,action,model,calls,tokens,cost_yuan}],days}`。提示词占位符 `{{title}}`、`{{content}}` 在调用时替换；AI 批量/助手调用写入用量表，本地规则引擎费用为 0。
- SQLite WAL 事务日志 PITR：`GET /api/v1/ops/pitr/journal`（`backup:run`）返回 WAL 归档状态（`mode:"wal"`、`wal_frames`、`commits`、`generations`、基准快照数、最早/最新时间等）；`POST /api/v1/ops/pitr/journal/preview` 请求体 `{target?,target_ms?}` 预览目标时间点回放结果；`POST /api/v1/ops/pitr/journal/restore` 请求体 `{target?,target_ms?,confirm:true}` 在保护备份后于临时库按提交边界回放并热恢复；`POST /api/v1/ops/pitr/journal/run` 手动触发 WAL 抓取与轮转维护。MySQL/PostgreSQL 沿用秒级/整站快照 PITR。
- 审核智能分派：设置 `workflow.auto_route`（默认 0）开启后新提交内容按当前步骤角色与待审量自动分派最空闲审核人；`workflow.sensitive_words`（换行/逗号分隔）命中标题/正文时在审核队列升高优先级；`POST /api/v1/content/review/route` 请求体 `{ids:[...],apply:true|false}` 返回智能队列（含 `priority`、`priority_reason`、`suggested_user_id`、`suggested_reason` 等），`apply=true` 时应用分配。
- 读者会员批量与导出：`POST /api/v1/readers/batch`（`user:manage`）请求体 `{ids:[...],plan:"member|free",extend_days?,plan_expires_at?,clear_expiry?}` 批量设为会员/免费/延长到期；`GET /api/v1/readers/export` 返回 CSV；后台读者列表新增列复选框与批量操作；到期提醒按 `newsletter.expiry_remind_days`（默认 7 天）在后台循环中发送并写 `kp_reader_reminders` 去重。
- 媒体批量操作：`POST /api/v1/media/batch` 请求体 `{ids:[...],action:"delete"|"optimize"}`；`optimize` 为选中图片预生成 WebP 派生缓存并返回节省字节数，`delete` 删除未被引用的媒体并跳过仍被引用的条目；后台媒体库支持多选后执行“批量优化为 WebP”或“批量删除”。
- 安装器增强：`POST /api/test-db` 测试数据库连接（同安装配置字段）；`GET /api/preflight` 返回环境预检项；`GET /api/logs/download` 下载安装器日志（需安装令牌）；`POST /api/action` 新增 `cert` 动作，安装/升级/证书动作支持 `acmeDomain/acmeEmail/acmeWebroot/acmeStaging` 等字段；Web 安装器新增对应表单与日志下载入口。
- Docker HA：`docker-compose.ha.yml`、`deploy/Caddyfile.ha` / `deploy/Caddyfile.ha-tls`、`scripts/docker-ha-up.sh` 提供双 Kernpad 副本 + MySQL 8.4 + Redis 7 + Meilisearch + RustFS（S3 兼容）+ Caddy 前导编排；`scripts/docker-ha-up.sh update` 按 `kernpad-b` → `kernpad-a` 顺序滚动重建并通过健康检查；MySQL/PostgreSQL 迁移使用数据库 advisory lock 串行化，双副本并发启动安全。plain Compose 自身不会自动滚动；TLS 模式需设置 `KERNPAD_HA_DOMAIN` 并提供 `/certs/fullchain.pem`、`privkey.pem`。

## WAL 帧归档 PITR 与 Meilisearch 兼容

- SQLite WAL PITR：`/api/v1/ops/pitr/journal` 系列接口保持兼容，`mode` 为 `wal`；后台每 50ms 抓取完整 WAL 帧，事务按提交边界归档，基准快照 + WAL 重建按目标时间回放到最后一个不晚于目标的提交并执行 `quick_check`。WAL 归档目录为 `data/backups/pitr/wal`，基线轮转阈值 15 分钟或 32MB，默认保留 168 小时/最多 100 代（`ops.pitr_journal_keep_hours`）。仅 SQLite 生效。
- 对象存储环境变量：`KERNPAD_STORAGE_DRIVER`（`s3`）、`KERNPAD_STORAGE_ENDPOINT`（浏览器可达地址）、`KERNPAD_STORAGE_INTERNAL_ENDPOINT`（容器内地址）、`KERNPAD_STORAGE_REGION`、`KERNPAD_STORAGE_BUCKET`、`KERNPAD_STORAGE_ACCESS_KEY`、`KERNPAD_STORAGE_SECRET_KEY`、`KERNPAD_STORAGE_PUBLIC_BASE`、`KERNPAD_STORAGE_PATH_PREFIX`、`KERNPAD_STORAGE_FORCE_PATH_STYLE`、`KERNPAD_STORAGE_PRIVATE`；启动时写入设置并覆盖同名已存值。
- Meilisearch 客户端兼容修复：索引创建 `POST /indexes`、设置 `PATCH /indexes/{uid}/settings`、文档写入 `POST /indexes/{uid}/documents`、删除 `DELETE` / `POST /indexes/{uid}/documents/delete-batch`，并轮询异步任务结果；`/api/v1/search/meili/status|test|reindex`、`/api/v1/ops/search-wizard*` 行为不变。
- Docker HA TLS：`deploy/Caddyfile.ha-tls` 使用 `KERNPAD_HA_DOMAIN`（Compose 传入 Caddy 容器）与 `/certs/fullchain.pem`、`/certs/privkey.pem`；同时提供 Kernpad HTTPS 与 S3 HTTPS 站点/端口；`KERNPAD_HA_CADDYFILE`、`KERNPAD_HA_CERT_DIR`、`KERNPAD_HA_HTTPS_PORT`、`KERNPAD_HA_S3_HTTPS_PORT` 可调。HA 编排服务包含 `kernpad-a/b`、`caddy`、`mysql`、`redis`、`meilisearch`、`rustfs`、`rustfs-init`。

## 性能指标、升级恢复与告警通道健康

- 指标端点：`GET /metrics` 公开返回 Prometheus 文本格式，包含 `kernpad_http_requests_total`、`kernpad_http_errors_total`、`kernpad_http_inflight`、`kernpad_http_duration_ms_total`、`kernpad_uptime_seconds`、`kernpad_goroutines`、`kernpad_http_latency_ms_p50/p95/p99/max`、`kernpad_http_slow_requests_total`、`kernpad_db_queries_total`、`kernpad_db_slow_queries_total`、`kernpad_memory_alloc_bytes`、队列/补偿/告警/恢复/备份 gauge 与自定义计数器。
- 可观测性扩展：`GET /api/v1/ops/observability`（`settings:write`）新增/扩展 `metrics`（`latency_samples`、`avg/p50/p95/p99/max_ms`、`slow_requests_total`、`slow_queries_total`、`db_queries_total`、`slow_request_threshold_ms`、`slow_query_threshold_ms`、`slow_requests`、`slow_queries`）、`backlog_history`（最近最多 2880 个 30 秒采样点，含 `jobs_pending/jobs_failed/jobs_running/compensation_pending/compensation_failed/alerts_active/p95_ms`）、`alert_channels`（逐通道 `type/endpoint/ok/status_code/error/checked/checked_at`）与 `update_recovery`（读取 `data/update-state.json`）。`POST /api/v1/ops/observability/alerts/test` 返回 `{ok,configured,results:[...],tested_at,error?}` 并刷新通道健康视图；`POST /api/v1/ops/notify/test` 保持兼容。
- 阈值环境变量：`KERNPAD_SLOW_REQUEST_MS`（默认 1000ms）、`KERNPAD_SLOW_QUERY_MS`（默认 500ms）；慢请求经过请求日志中间件时写入 `slow_request` 结构化日志（含 `request_id/method/path/status/duration_ms`），慢查询记录到 recent `slow_queries` 历史（最多 100 条）。
- 升级中断恢复：升级前写入 `data/update.pending`，启动时消费该标记，清理目标旁的 `.new/.part` 临时文件，目标二进制缺失且 `.bak` 存在时自动恢复，并将结果写入 `data/update-state.json`（`status:"recovered_on_boot"`、`cleaned_files`、`restored_backup`、版本/时间/消息），在 `/api/v1/ops/observability` 的 `update_recovery` 暴露。
- 告警通道健康：`notifications.im_channels` 每通道发送结果记录为 `{type,endpoint,ok,status_code,error,checked,checked_at}`，端点地址脱敏；`GET /api/v1/ops/observability` 的 `alert_channels` 返回最近一次探测结果，未探测时返回 `checked:false`。

## 版本比较、PITR 镜像、DR Webhook 与点赞验证码

- 版本比较：`internal/update.CompareVersions` 与安装脚本统一使用带 epoch 的版本比较规则：先比纪元再逐段比较数字。旧纪元版本排在当前 1.x 之前；同一纪元内按数字比较（如 `1.0.0 < 1.9.0 < 1.10.0 < 2.0.0`）。自更新降级判断、插件/主题自动更新、安装器升级/降级守卫均使用该规则。
- WAL PITR 自动异地镜像：`ops.pitr_wal_mirror_seconds`（默认 30，范围 5–3600）；后台把 `data/backups/pitr/wal/{state.json,base-*,wal-*,commits-*}` 增量同步到 `ops.backup_mirror/pitr/wal/<name>`；启用 `backup.remote=1` 时同步上传 S3 `<backup.prefix>/pitr/wal/<name>`（`backup.remote` 需已配置 storage）。`GET /api/v1/ops/pitr/journal` 返回的 `wal.mirror` 含 last_at/error/files/count。
- 灾备 failover webhook：设置 `dr.failover_webhook`（空则不发送）。`POST /api/v1/ops/dr/run`（及应用内定时编排）比较上次 `dr.last_status`，首次非 ok 时 POST JSON `{event:"failover",status,message,target_name,target_url,backup,run_id,time}`，由 fail 恢复为 ok 时 POST `{event:"recovered",...}`；5 秒超时，失败只记日志不影响编排。
- 点赞验证码：`comments.like_captcha` 默认 `1`；`POST/DELETE /api/v1/comment/{id}/like` 校验 `captcha_id/captcha`（可放 JSON body 或查询参数），验证码由 `GET /api/v1/comments/captcha` 提供；前端主题 Nova 点赞遇 `captcha_invalid` 时自动拉起验证码题重试。
- 对象删除重试：`storage.delete_max_retries` 默认 20（1–100）；`storage.delete` 任务第 N 次失败后等待 `min(1m × 2^(N-1), 6h)`，超过上限转补偿队列。
- 备份默认上限：`ops.backup_media_max_file_mb=100`、`ops.backup_media_max_objects=50000`、`ops.backup_media_max_total_gb=32`。
- 旧结构跨库迁移：`RestoreFromMigration` 与整站/逻辑备份恢复接受 `schema_version <= 当前版本` 的备份；旧备份按目标表列映射导入，后加列使用结构默认值，新增表在恢复前清空，`kp_meta.schema_version` 保持当前版本；来自更新版本的备份仍拒绝（`schema_mismatch`/`bad_backup`）。

## 版本比较、WAF 默认策略与可信代理

- 版本比较：带 epoch 的版本比较规则在 `internal/update`、安装脚本与安装器中一致；旧纪元版本均早于当前 1.x/2.x，同一纪元内按数字段比较（1.10.0 > 1.9.0）。
- WAF 默认与边界：`security.waf_enabled` 默认 `1`；`clientIP` 仅在直连对端为回环/私有地址时解析 `X-Forwarded-For` 最右跳，公网直连不信任伪造头；`/assets/`、`/themes/`、`/media/`、`/uploads/`、`/favicon.ico`、`/healthz`、`/metrics` 不占用每 IP 限速额度；匿名页面缓存命中前先执行同一个 WAF 检查，单个请求只计数一次，避免命中缓存绕过封禁。
- 默认策略：`security.rate_limit_rpm` 默认 240、`security.waf_ban_minutes` 默认 10；`ops.drill_interval_hours` 默认 24，恢复演练默认每 24 小时自动运行。
- 发布版本：二进制默认版本由 `assets.go` 的 `Version` 决定（当前 `1.0.0`），安装器 `installer_version`、`docker-compose*.yml` 与部署脚本默认标签保持一致；可用 `-ldflags "-X kernpad.Version=<版本>"` 覆盖。
