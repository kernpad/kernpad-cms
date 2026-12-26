<#
.SYNOPSIS
  构建、打包、签名 SEO JSON-LD 插件，并更新 plugins/catalog/catalog.json。

.DESCRIPTION
  流程：
    1. 用 Go 交叉编译 wasip1/wasm（-buildmode=c-shared，必须导出 kp_alloc / kp_dispatch / _initialize / memory）
    2. 用 plugins/seo-jsonld/verify 校验导出符号与行为（含 JSON 转义、slot 过滤）
    3. 组装 .kpkg（manifest.yaml + plugin.wasm + README.md），用 kpkgtool 签名
    4. 合并完整 manifest（签名只覆盖 plugin.wasm，因此补回 hooks/description 后签名仍有效）
    5. 校验签名、更新 catalog.json（字节级 UTF-8 写入，保留 hello-badge）

.PARAMETER GoExe    Go 可执行文件路径，默认自动探测
.PARAMETER PrivKey  签名私钥（hex，64 字节），默认是本仓库开发用密钥
.PARAMETER PubKey   与 PrivKey 配对的公钥（hex，32 字节），用于签名校验
.PARAMETER KeepStage 保留 .build 中间目录

.NOTES
  构建命令（等价手工执行，PowerShell）：
    $env:GOROOT      = "D:\software\Go"   # 本机 PATH 里没有 go，且 GOROOT 可能指向不存在的 .toolchain
    $env:GOOS        = "wasip1"
    $env:GOARCH      = "wasm"
    $env:CGO_ENABLED = "0"
    go build -buildmode=c-shared -trimpath -ldflags "-s -w" -o plugins\catalog\seo-jsonld.wasm .\plugins\seo-jsonld

  为什么必须是 c-shared 而不是默认 buildmode：
    - 默认 buildmode 导出 `_start`（WASI 命令行入口）；宿主不调用 _start，Go 运行时永远不会初始化。
    - c-shared 导出 `_initialize`（WASI reactor 约定）。宿主加载后调用一次 `_initialize`，
      之后 kp_alloc / kp_dispatch 才能工作（否则 trap: runtime.notInitialized）。
    - 两种模式都无法去掉 wasi_snapshot_preview1 导入（Go 运行时的 syscall 实现），
      所以宿主必须实例化 wasi_snapshot_preview1。详见 README「宿主要求」。
#>
[CmdletBinding()]
param(
  [string]$GoExe = "",
  [string]$PrivKey = "33dd6b5cdf43e7fd227af6b4f8a3dce6414a58e66c8b60a49179bdb997522b8adf116020a32bc658107e71072d02e7f1de6416dd54ee48ab148d3c18fcc91f6e",
  [string]$PubKey = "df116020a32bc658107e71072d02e7f1de6416dd54ee48ab148d3c18fcc91f6e",
  [switch]$KeepStage
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

$pluginDir   = $PSScriptRoot
$root        = Split-Path -Parent (Split-Path -Parent $pluginDir)
$catalogDir  = Join-Path $root "plugins\catalog"
$stageDir    = Join-Path $pluginDir ".build"
$wasmOut     = Join-Path $catalogDir "seo-jsonld.wasm"
$kpkgOut     = Join-Path $catalogDir "seo-jsonld.kpkg"
$catalogJson = Join-Path $catalogDir "catalog.json"

Add-Type -AssemblyName System.IO.Compression | Out-Null
Add-Type -AssemblyName System.IO.Compression.FileSystem | Out-Null

function Write-Step([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }

function Resolve-Go {
  param([string]$Explicit)
  $cands = @()
  if ($Explicit) { $cands += $Explicit }
  $cmd = Get-Command go -ErrorAction SilentlyContinue
  if ($cmd) { $cands += $cmd.Source }
  $cands += "D:\software\Go\bin\go.exe"
  $cands += (Join-Path $root ".toolchain\go\bin\go.exe")
  foreach ($c in $cands) {
    if ($c -and (Test-Path -LiteralPath $c)) { return (Resolve-Path -LiteralPath $c).Path }
  }
  throw "找不到 go 可执行文件；请用 -GoExe 指定（本机为 D:\software\Go\bin\go.exe）。"
}

# 运行 go 并同时拿到 stdout/stderr。
# 注意：PowerShell 5.1 下用 `2>&1` 会把原生 stderr 变成 ErrorRecord，配合 EAP=Stop 会直接抛异常，
# 所以这里把 stderr 重定向到临时文件再读。
function Invoke-Go {
  param([string[]]$GoArgs, [switch]$AllowFail)
  $errFile = Join-Path ([System.IO.Path]::GetTempPath()) ("kpg-" + [guid]::NewGuid().ToString("N") + ".log")
  try {
    $out  = & $script:GoExe @GoArgs 2> $errFile | Out-String
    $code = $LASTEXITCODE
    $err  = if (Test-Path -LiteralPath $errFile) { [System.IO.File]::ReadAllText($errFile) } else { "" }
  } finally {
    if (Test-Path -LiteralPath $errFile) { Remove-Item -LiteralPath $errFile -Force -ErrorAction SilentlyContinue }
  }
  $text = ($out + $err).Trim()
  if ($code -ne 0 -and -not $AllowFail) {
    throw ("go {0} 失败（exit {1}）:`n{2}" -f ($GoArgs -join " "), $code, $text)
  }
  [pscustomobject]@{ Code = $code; Out = $text }
}

function Set-EnvOrClear {
  param([string]$Name, $Value)
  if ($null -eq $Value -or $Value -eq "") {
    Remove-Item -LiteralPath "Env:$Name" -ErrorAction SilentlyContinue
  } else {
    Set-Item -LiteralPath "Env:$Name" -Value $Value
  }
}

function New-ZipFromFiles {
  param([string]$Path, [string[]]$Names, [hashtable]$Contents)
  if (Test-Path -LiteralPath $Path) { Remove-Item -LiteralPath $Path -Force }
  $fs = [System.IO.File]::Open($Path, [System.IO.FileMode]::Create)
  try {
    $zip = New-Object System.IO.Compression.ZipArchive($fs, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
      foreach ($n in $Names) {
        $entry = $zip.CreateEntry($n, [System.IO.Compression.CompressionLevel]::Optimal)
        $s = $entry.Open()
        try {
          $bytes = $Contents[$n]
          $s.Write($bytes, 0, $bytes.Length)
        } finally { $s.Dispose() }
      }
    } finally { $zip.Dispose() }
  } finally { $fs.Dispose() }
}

function Read-ZipEntryText {
  param([string]$ZipPath, [string]$EntryName)
  $zip = [System.IO.Compression.ZipFile]::OpenRead($ZipPath)
  try {
    $e = $zip.GetEntry($EntryName)
    if ($null -eq $e) { throw "$ZipPath 缺少 $EntryName" }
    $sr = New-Object System.IO.StreamReader($e.Open(), [System.Text.Encoding]::UTF8)
    try { return $sr.ReadToEnd() } finally { $sr.Dispose() }
  } finally { $zip.Dispose() }
}

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

# ---------------------------------------------------------------- 0. Go 环境
$script:GoExe = Resolve-Go -Explicit $GoExe
$goRoot = Split-Path -Parent (Split-Path -Parent $script:GoExe)
if (Test-Path -LiteralPath (Join-Path $goRoot "src\runtime")) { $env:GOROOT = $goRoot }
$ver = (Invoke-Go @("version")).Out
Write-Step "Go: $($script:GoExe) ($ver)"

$manifestPath  = Join-Path $pluginDir "manifest.yaml"
$readmePath    = Join-Path $pluginDir "README.md"
$manifestText  = [System.IO.File]::ReadAllText($manifestPath, [System.Text.Encoding]::UTF8)
$manifestBytes = $utf8NoBom.GetBytes(($manifestText -replace "`r`n", "`n"))
$readmeBytes   = if (Test-Path -LiteralPath $readmePath) { [System.IO.File]::ReadAllBytes($readmePath) } else { $null }

try {
  # -------------------------------------------------------------- 1. 编译 wasm
  Write-Step "编译 wasm (wasip1/c-shared)"
  $oldGoos = $env:GOOS; $oldGoarch = $env:GOARCH; $oldCgo = $env:CGO_ENABLED
  try {
    $env:GOOS = "wasip1"; $env:GOARCH = "wasm"; $env:CGO_ENABLED = "0"
    Push-Location $pluginDir
    try {
      Invoke-Go @("build", "-buildmode=c-shared", "-trimpath", "-ldflags", "-s -w", "-o", $wasmOut, ".") | Out-Null
    } finally { Pop-Location }
  } finally {
    Set-EnvOrClear "GOOS" $oldGoos
    Set-EnvOrClear "GOARCH" $oldGoarch
    Set-EnvOrClear "CGO_ENABLED" $oldCgo
  }
  $wasmBytes = [System.IO.File]::ReadAllBytes($wasmOut)
  if ($wasmBytes.Length -lt 100000) { throw "wasm 体积异常（$($wasmBytes.Length) 字节），构建可能失败。" }
  if ($wasmBytes.Length -gt 12MB) { throw "wasm 体积 $($wasmBytes.Length) 字节，超过宿主 16MB 模块上限的安全余量。" }
  Write-Step "生成 $wasmOut ($($wasmBytes.Length) 字节)"

  # ------------------------------------------- 2. 导出符号 + 行为自检（宿主环境）
  Write-Step "校验导出符号与槽位行为"
  Push-Location $root
  try { $r = Invoke-Go @("run", ".\plugins\seo-jsonld\verify", "-wasm", $wasmOut) } finally { Pop-Location }
  Write-Host $r.Out

  # ----------------------------------------------------------- 3. 组装 + 签名
  Write-Step "组装 kpkg 并签名"
  if (Test-Path -LiteralPath $stageDir) { Remove-Item -LiteralPath $stageDir -Recurse -Force }
  New-Item -ItemType Directory -Path $stageDir | Out-Null

  $unsigned = Join-Path $stageDir "seo-jsonld-unsigned.kpkg"
  $signed   = Join-Path $stageDir "seo-jsonld-signed.kpkg"
  $names    = @("manifest.yaml", "plugin.wasm")
  $contents = @{ "manifest.yaml" = $manifestBytes; "plugin.wasm" = $wasmBytes }
  if ($null -ne $readmeBytes) { $names += "README.md"; $contents["README.md"] = $readmeBytes }
  New-ZipFromFiles -Path $unsigned -Names $names -Contents $contents

  Push-Location $root
  try { Invoke-Go @("run", ".\tools\kpkgtool", "sign", "-key", $PrivKey, $unsigned, $signed) | Out-Null } finally { Pop-Location }

  $signedManifest = Read-ZipEntryText -ZipPath $signed -EntryName "manifest.yaml"
  $mSum = [regex]::Match($signedManifest, "(?m)^checksum:\s*(\S+)\s*$")
  $mSig = [regex]::Match($signedManifest, "(?m)^signature:\s*(\S+)\s*$")
  if (-not $mSig.Success) { throw "签名失败：kpkgtool 输出里没有 signature 字段。`n$signedManifest" }
  $signature = $mSig.Groups[1].Value

  # checksum 必须等于 plugin.wasm 的 sha256（签名只覆盖 plugin.wasm）。
  # 注意 kpkgtool sign 会把 checksum 写成空串（manifest 里是 checksum: ""），此时跳过比对，
  # 最终 manifest 里由本脚本写入真实值。
  $sha = (Get-FileHash -LiteralPath $wasmOut -Algorithm SHA256).Hash.ToLower()
  if ($mSum.Success) {
    $sumFromPkg = $mSum.Groups[1].Value.Trim('"').ToLower() -replace "^sha256:", ""
    if ($sumFromPkg -and $sumFromPkg -ne $sha) { throw "checksum 不一致：kpkg=$sumFromPkg wasm=$sha" }
  }

  # ---------------------------- 4. 完整 manifest（把 kpkgtool 丢掉的字段补回来）
  $finalManifest = ($manifestText -replace "`r`n", "`n").TrimEnd() + "`n" +
                   "checksum: $sha`n" +
                   "signature: $signature`n"
  $finalContents = @{ "manifest.yaml" = $utf8NoBom.GetBytes($finalManifest); "plugin.wasm" = $wasmBytes }
  if ($null -ne $readmeBytes) { $finalContents["README.md"] = $readmeBytes }
  New-ZipFromFiles -Path $kpkgOut -Names $names -Contents $finalContents
  Write-Step "生成 $kpkgOut ($((Get-Item -LiteralPath $kpkgOut).Length) 字节)"

  # ------------------------------------------------------ 5. 校验签名 + 打包
  Write-Step "校验 kpkg 签名"
  Push-Location $root
  try { $r = Invoke-Go @("run", ".\tools\kpkgtool", "verify", "-key", $PubKey, $kpkgOut) } finally { Pop-Location }
  Write-Host $r.Out

  $checkManifest = Read-ZipEntryText -ZipPath $kpkgOut -EntryName "manifest.yaml"
  foreach ($need in @("id: seo-jsonld", "hooks:", "- slot.render", "plugin.wasm", "signature:")) {
    if ($checkManifest -notmatch [regex]::Escape($need)) { throw "最终 manifest 缺少 `"$need`":`n$checkManifest" }
  }

  # ------------------------------------------------------- 6. 更新 catalog.json
  Write-Step "更新 catalog.json"
  $json = [System.IO.File]::ReadAllText($catalogJson, [System.Text.Encoding]::UTF8)
  # Windows PowerShell 5.1 的 ConvertFrom-Json 把顶层数组当成"一个"对象送进管道，
  # 直接用 @(...) 会得到嵌套数组；必须 foreach 展开。
  $doc = ConvertFrom-Json -InputObject $json
  $entries = @()
  foreach ($e in $doc) { $entries += $e }
  $nameFromManifest = [regex]::Match($manifestText, "(?m)^name:\s*(.+)$").Groups[1].Value.Trim()
  $descFromManifest = [regex]::Match($manifestText, "(?m)^description:\s*(.+)$").Groups[1].Value.Trim()
  $verFromManifest  = [regex]::Match($manifestText, "(?m)^version:\s*(.+)$").Groups[1].Value.Trim()
  $authFromManifest = [regex]::Match($manifestText, "(?m)^author:\s*(.+)$").Groups[1].Value.Trim()

  $entry = [pscustomobject][ordered]@{
    id          = "seo-jsonld"
    name        = $nameFromManifest
    version     = $verFromManifest
    description = $descFromManifest
    author      = $authFromManifest
    downloads   = 0
    verified    = $true
    file        = "seo-jsonld.kpkg"
  }
  $kept   = @($entries | Where-Object { $_.PSObject.Properties["id"] -and $_.id -ne "seo-jsonld" })
  $merged = @($kept + $entry)

  $jsonText = ConvertTo-Json -InputObject $merged -Depth 8
  # Windows PowerShell 5.1 的 ConvertTo-Json 会把非 ASCII 转成 \uXXXX；还原成真正的 UTF-8 字符。
  $sb = New-Object System.Text.StringBuilder
  $last = 0
  foreach ($m in [regex]::Matches($jsonText, '\\u([0-9a-fA-F]{4})')) {
    [void]$sb.Append($jsonText.Substring($last, $m.Index - $last))
    [void]$sb.Append([char][Convert]::ToInt32($m.Groups[1].Value, 16))
    $last = $m.Index + $m.Length
  }
  [void]$sb.Append($jsonText.Substring($last))
  [System.IO.File]::WriteAllText($catalogJson, $sb.ToString() + "`r`n", $utf8NoBom)

  # 回读校验（UTF-8 无 BOM、条目齐全）
  $check = ConvertFrom-Json -InputObject ([System.IO.File]::ReadAllText($catalogJson, [System.Text.Encoding]::UTF8))
  $ids = @()
  foreach ($e in $check) { $ids += $e.id }
  if ($ids -notcontains "hello-badge") { throw "catalog.json 丢失 hello-badge 条目" }
  if ($ids -notcontains "seo-jsonld")  { throw "catalog.json 缺少 seo-jsonld 条目" }
  $head = [System.IO.File]::ReadAllBytes($catalogJson)
  if ($head[0] -eq 0xEF -and $head[1] -eq 0xBB) { throw "catalog.json 被写入了 UTF-8 BOM" }
  Write-Host ("catalog.json 条目: " + ($ids -join ", "))

  Write-Step "完成"
  Write-Host "  wasm : $wasmOut"
  Write-Host "  kpkg : $kpkgOut"
  Write-Host "  pub  : $PubKey"
  Write-Host "  信任公钥写入后台设置 plugins.trust_key 后，catalog 安装才会显示 verified。"
}
finally {
  if (-not $KeepStage -and (Test-Path -LiteralPath $stageDir)) {
    Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
  }
}
