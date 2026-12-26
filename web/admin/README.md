# Kernpad 管理后台

Kernpad CMS 的 Vue 3 单页管理界面。构建产物会被嵌入 Go 二进制，由后端在 `/admin/` 路径下提供。

## 开发

系统 PATH 中没有 Node.js 时，使用 DSH 运行时提供的可执行文件：

```powershell
$node = "C:\Users\zhang\.dsh\dsh-runtimes\dsh-primary-runtime\dependencies\node\bin\node.exe"
$pnpm = "C:\Users\zhang\.dsh\dsh-runtimes\dsh-primary-runtime\dependencies\pnpm\bin\pnpm.mjs"

# 在 web/admin 目录内
& $node $pnpm install
& $node $pnpm dev
```

开发服务器默认监听 `http://localhost:5173/admin/`，并把 `/api` 代理到 `http://127.0.0.1:8080`（见 `vite.config.js`）。如果后端端口不同，改代理目标即可。

## 构建

```powershell
$node = "C:\Users\zhang\.dsh\dsh-runtimes\dsh-primary-runtime\dependencies\node\bin\node.exe"
$pnpm = "C:\Users\zhang\.dsh\dsh-runtimes\dsh-primary-runtime\dependencies\pnpm\bin\pnpm.mjs"

& $node $pnpm build
```

等价于 `vite build`，输出到 `web/admin/dist/`。构建脚本不运行 `vue-tsc`，避免类型检查阻塞发布；`api.ts` / `session.ts` 由 esbuild 直接转译。

构建完成后应有：

```
dist/
  index.html
  assets/
    index-*.js
    index-*.css
    ...按路由拆分的页面 chunk
```

## 目录

```
web/admin/
  index.html            入口 HTML，内联 SVG favicon
  vite.config.js        base=/admin/、构建输出、开发代理
  package.json          依赖与脚本
  pnpm-workspace.yaml   允许 esbuild 构建脚本（pnpm 11）
  src/
    main.js             应用入口，注册 Element Plus / 图标 / 全局样式
    App.vue             仅承载 router-view
    router.js           /admin/ 下的全部路由与登录守卫
    api.ts              fetch 封装、CSRF、401 处理、统一错误提示
    session.ts          登录态、权限、can()、站点信息
    utils.js            日期、状态、Markdown、slug、字节等工具
    styles/base.css     设计系统与 Element Plus 变量覆盖
    components/         外壳、侧栏、命令面板、媒体选择器、空状态等
    views/              15 个页面
```

## 路由

| 路径 | 页面 |
| --- | --- |
| `/admin/login` | 登录 |
| `/admin` | 仪表盘 |
| `/admin/content` | 内容列表（文章 / 页面 / 回收站） |
| `/admin/content/new?type=post\|page` | 新建内容 |
| `/admin/content/:id` | 编辑内容 |
| `/admin/media` | 媒体库 |
| `/admin/taxonomy` | 分类 / 标签 / 系列 |
| `/admin/comments` | 评论审核 |
| `/admin/appearance` | 外观（主题、主题设置、菜单） |
| `/admin/users` | 用户管理 |
| `/admin/profile` | 个人中心 |
| `/admin/plugins` | 已安装插件 |
| `/admin/plugins/market` | 插件市场 |
| `/admin/settings` | 设置（7 个分组） |
| `/admin/ops` | 运维（概览 / 备份 / 任务 / 审计 / 日志 / 数据库） |
| `/admin/ops/audit` | 重定向到 `/admin/ops?tab=audit` |
| 其他 | 404 |

## 交互约定

- 所有请求走 `src/api.ts`，自动携带 Cookie 与 `X-CSRF-Token`（内存 + `localStorage.kp_csrf`）。
- 401 会清空登录态并跳转 `/admin/login?next=...`。
- 导航守卫在首次进入时请求 `/api/v1/me`；未登录跳登录，无权限页面由外壳渲染 403 空状态。
- `Ctrl/Cmd + K` 打开命令面板，可跳转页面或直接新建文章。
- 编辑器每 30 秒把草稿写入 `localStorage`（键 `kp_draft_*`），服务器保存后清除；版本冲突 409 时提供“重新加载 / 覆盖保存”。
- 日期统一显示 `YYYY-MM-DD HH:mm`，仪表盘动态使用相对时间。

## 已知限制

- 主题设置按 `theme.<themeId>.settings`（JSON）提交，但当前后端设置白名单（`internal/server/handlers_manage.go` 的 `settingPrefixes`）尚未包含 `theme.`，保存会被拒绝。界面会保留修改并提示后端开放该前缀；未修改任何 Go 代码。
- 未实现内容版本历史 UI（后端 `/content/{id}/revisions` 已存在，编辑器当前只处理 409 冲突）。
- 未实现拖拽排序菜单/分类，使用上移/下移按钮完成排序。
- 邮件测试发送、Webhook 测试等依赖后端尚未提供的接口，未做假按钮。
- 构建产物体积较大（Element Plus 全量引入 + 全量图标），后续可按需引入优化。

## 设计

- 品牌色：`#4F46E5` / `#4338CA` / `#A855F7`，深底 `#1E1B4B`，页面底 `#F6F7FB`。
- 字体：`Inter, "PingFang SC", "Microsoft YaHei", system-ui, sans-serif`。
- 侧栏深靛色，选中项蓝紫渐变；内容区 64px 顶栏；桌面固定侧栏，<900px 抽屉 + 底部 4 个 tab。
- Element Plus 的 CSS 变量在 `src/styles/base.css` 中统一下调为品牌色，不使用默认 `#409EFF`。
- 无外部图片、字体或 CDN，品牌标志为内联 SVG。
