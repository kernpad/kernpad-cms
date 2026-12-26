# SEO JSON-LD 结构化数据插件

为文章页注入 [schema.org](https://schema.org) JSON-LD，让搜索引擎生成富媒体摘要（Google Rich Results）。

- 插件 ID：`seo-jsonld`
- 版本：`1.0.0`
- 钩子：`slot.render`（仅在 `head` 槽位、且页面有 URL 时输出）
- 权限：无
- 依赖：仅 Go 标准库，无第三方依赖

## 目录

```
plugins/seo-jsonld/
  main.go          # WASM 插件本体（wasip1 构建标签）
  manifest.yaml    # 插件清单
  build.ps1        # 构建 + 打包 + 签名 + 更新 catalog.json
  verify/main.go   # 独立自检程序（导出符号、转义、槽位行为）
plugins/catalog/
  seo-jsonld.wasm  # 产物
  seo-jsonld.kpkg  # 产物（已签名）
  catalog.json     # 已追加条目
```

## 构建

```powershell
pwsh -File plugins\seo-jsonld\build.ps1
```

等价的手工命令（本机 `go` 不在 PATH，需先修 `GOROOT`）：

```powershell
$env:GOROOT      = "D:\software\Go"
$env:GOOS        = "wasip1"
$env:GOARCH      = "wasm"
$env:CGO_ENABLED = "0"
go build -buildmode=c-shared -trimpath -ldflags "-s -w" `
  -o plugins\catalog\seo-jsonld.wasm .\plugins\seo-jsonld

# 自检（不需要宿主）：导出符号 + JSON 转义 + 槽位过滤
go run .\plugins\seo-jsonld\verify -wasm plugins\catalog\seo-jsonld.wasm
```

`build.ps1` 会：编译 wasm → 跑 `verify` 自检 → 组装 `.kpkg` → `kpkgtool sign` 签名 → 把签名合并回带 `hooks` 的完整 manifest → `kpkgtool verify` 校验 → 以 UTF-8（无 BOM）更新 `plugins/catalog/catalog.json`（保留 `hello-badge`）。

> `kpkgtool sign` 的本地 manifest 结构只保留 id/name/version/api/entry/checksum/signature，直接用它输出会丢掉 `hooks`、`description`。签名只覆盖 `plugin.wasm`，所以脚本签名后再把完整 manifest 合并回去，签名依然有效。

`build.ps1` 里内置的是**开发用密钥**，仅为了让产物可复现校验；生产请用 `go run ./tools/kpkgtool keygen` 生成自己的密钥，并把公钥写入后台设置 `plugins.trust_key`。

默认开发公钥：

```
df116020a32bc658107e71072d02e7f1de6416dd54ee48ab148d3c18fcc91f6e
```

## 安装

后台 → 插件 → 从目录安装（`catalog.json` 里的 `seo-jsonld` 条目），启用后在「插件钩子」里确认 `slot.render → SEO 结构化数据` 已绑定。启用时宿主会签出插件并写入 `plugins/seo-jsonld/`。

## ABI

宿主以 wazero + WASI 加载 `plugin.wasm`，约定：

| 导出 | 签名 | 说明 |
| --- | --- | --- |
| `kp_alloc` | `(n uint32) uint32` | 返回 ≥ n 字节可写内存；本插件返回固定 1 MiB 全局 buffer 的基址 |
| `kp_dispatch` | `(hook uint32, ptr uint32, n uint32) uint32` | 从内存读 n 字节 JSON，返回 `[uint32 LE 长度][JSON UTF-8]` 的地址；`0` 表示无输出 |
| `_initialize` | `() -> ()` | WASI reactor 入口；宿主须在 `kp_alloc` 之前调用一次 |

钩子编号（以 `internal/plugin/manager.go` 的 `knownHooks` 为准）：

| 编号 | 名称 |
| --- | --- |
| 1 | `filter.content_html` |
| 2 | `slot.render` |
| 3 | `action.after_save` |
| 4 | `action.after_publish` |

### 输入

```json
{"slot":"head","page":{"title":"文章标题","url":"https://site/posts/slug","type":"post","description":"摘要","published":"2026-12-09T04:00:00+08:00","author":"admin","site":"站点名"}}
```

### 输出

```json
{"html":"<script type=\"application/ld+json\">{\"@context\":\"https://schema.org\",\"@type\":\"Article\",\"headline\":\"文章标题\",...}</script>"}
```

规则：

- 仅当 `slot == "head"` 且 `page.url` 非空时返回内容，其他槽位一律 `{"html":""}`（钩子 1/3/4 直接返回 `0`）。
- `page.type == "page"` → `WebPage`，其余（含 `post`）→ `Article`。
- `description` 为空时不输出该字段。
- 标题/描述里的 `"`、`\`、换行按 JSON 规则转义，并把 `<` 转成 `\u003c`，因此标题里出现 `</script>` 也不会提前闭合脚本标签。

## 自检程序

`plugins/seo-jsonld/verify` 用 wazero（仓库已有依赖）跑真实 wasm，断言：

1. 导出符号 `kp_alloc`/`kp_dispatch`/`_initialize`/`memory` 存在；
2. 恶意标题（含引号、反斜杠、`</script>`、`<img onerror>`）输出后仍是合法 JSON，且恰有一个 `</script>` 闭合标签，标题可原样解回；
3. 非 head 槽位、无 URL 页面输出空 html；钩子 3/4/1/99 返回 0；
4. 4KB 级长描述仍生成合法 JSON。

`-mode host` 会完全复刻 `internal/plugin` 的加载方式（不实例化 `wasi_snapshot_preview1`、不调用 `_initialize`），用于观察当前宿主的限制，见下节。

## 宿主要求（重要）

当前 `internal/plugin/manager.go` 的加载路径有两个限制，**Go 编译的插件在现状下无法被调用**：

1. `wazero.RuntimeConfig` 没有实例化 `wasi_snapshot_preview1`。Go 的 wasip1 产物必带 17 个 `wasi_snapshot_preview1.*` 导入，因此实例化直接失败：
   `module[wasi_snapshot_preview1] not instantiated`。
2. 模块配置用 `WithStartFunctions()`（空列表）显式清掉了默认的 `_start`，之后从不调用 `_initialize`，Go 运行时未初始化，调用 `kp_alloc` 会 trap：
   `wasm error: unreachable`（`runtime.notInitialized`）。

最小修复（2 处，仅宿主侧）：

```go
wasi_snapshot_preview1.Instantiate(ctx, rt)          // 1. 注册 WASI
// 2. 实例化后、kp_alloc 之前调用一次 reactor 入口
if init := mod.ExportedFunction("_initialize"); init != nil {
    if _, err := init.Call(ctx); err != nil { ... }
}
```

手工构造的 `hello-badge.wasm` 没有任何导入、也不需要运行时初始化，所以它在现状下能跑——这是唯一能在当前宿主运行的形态。

### 与任务书描述的差异（实测）

- 钩子名是 `action.after_save` / `action.after_publish`，不是 `after.save` / `after.publish`。
- `SlotHTML` 只传 `map[string]string{"slot": slot}`，不会带 `page` 对象；插件因此收不到标题/URL，只会输出空 html。要么宿主扩载荷，要么插件改由 `filter.content_html` 拿页面上下文。

## 已知限制

- 输出只保证 JSON-LD 结构合法，不校验 URL 是否可访问、时间格式是否合规。
- 同一页面重复渲染会重复注入（宿主每个 head 槽位调用一次）。
- 富媒体摘要实际生效还需页面本身可被搜索引擎抓取。
