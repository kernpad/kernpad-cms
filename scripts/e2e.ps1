#Requires -Version 5.1
<#
.SYNOPSIS
    End-to-end smoke test for Kernpad: install -> login -> content -> front page
    -> comments -> backups, against a throwaway server instance.

.DESCRIPTION
    One command:  pwsh -File scripts/e2e.ps1

    The script picks a free port, starts kernpad.exe with a temp data directory
    (building the binary first when it is missing), waits for /healthz, then runs
    the HTTP flow over a single WebSession so cookies, session and CSRF survive
    between steps. The temp server is always stopped and its data directory is
    deleted; the full log is kept in scripts/e2e-last.log.

    Exit code 0 when every step passed, 1 on the first failure (the failing step
    and response body are printed).

    Branch handling:
      * GET /api/v1/comments/captcha returning 404 is reported as skipped.
      * GET /api/v1/ops/backups/preview returning 404 is reported as skipped.
      * POST /api/v1/ops/backups falls back to POST /api/v1/ops/backup when the
        plural route is absent (the current backend implements the singular one).
      * POST /api/v1/comments falls back to the public POST /comment form when
        the JSON route is absent; the comment is still verified as pending
        through GET /api/v1/comments?status=pending.
    Backups are synchronous in the current backend: when no "backup.create" job
    shows up in /api/v1/ops/jobs the poll is reported as skipped instead of
    waiting for the full 30s timeout.

.NOTES
    PowerShell 7 is preferred; Windows PowerShell 5.1 also works.
#>
[CmdletBinding()]
param(
    # Fixed port for the throwaway server (0 = pick a free port).
    [int]$Port = 0,
    # Binary to test (default: <repo>/kernpad.exe).
    [string]$KernpadExe = '',
    # Rebuild kernpad.exe even if it already exists.
    [switch]$Rebuild,
    # Keep the temp data directory for debugging.
    [switch]$KeepTemp
)

$ErrorActionPreference = 'Stop'

$script:RepoRoot  = Split-Path -Parent $PSScriptRoot
$script:LogFile   = Join-Path $PSScriptRoot 'e2e-last.log'
$script:Session   = $null
$script:Csrf      = ''
$script:BaseUrl   = ''
$script:Results   = New-Object System.Collections.ArrayList
$script:Failure   = ''
$script:CurrentStep = 'startup'
$script:Server    = $null
$script:TempRoot  = ''
$script:ConfigPath = ''
$script:ExePath   = ''

# ---------------------------------------------------------------- logging ---

function Write-Log {
    param(
        [string]$Message,
        [ValidateSet('INFO', 'STEP', 'PASS', 'SKIP', 'FAIL', 'WARN')]
        [string]$Level = 'INFO'
    )
    $line = '{0} [{1,-4}] {2}' -f (Get-Date -Format 'HH:mm:ss'), $Level, $Message
    $color = switch ($Level) {
        'PASS' { 'Green' }
        'FAIL' { 'Red' }
        'SKIP' { 'Yellow' }
        'WARN' { 'Yellow' }
        'STEP' { 'Cyan' }
        default { 'Gray' }
    }
    Write-Host $line -ForegroundColor $color
    Add-Content -LiteralPath $script:LogFile -Value $line -Encoding UTF8
}

function Add-Result {
    param([string]$Step, [string]$Status, [string]$Detail = '')
    [void]$script:Results.Add([pscustomobject]@{ Step = $Step; Status = $Status; Detail = $Detail })
}

function Fail-Step {
    param([string]$Message, $Response)
    if ($null -ne $Response) {
        try { $script:Failure = [string]$Response.Text } catch { $script:Failure = '' }
    }
    throw [System.Exception]::new($Message)
}

# ------------------------------------------------------------ http helpers ---

function ConvertFrom-JsonSafe {
    param([string]$Text)
    if ([string]::IsNullOrWhiteSpace($Text)) { return $null }
    try { return ($Text | ConvertFrom-Json) } catch { return $null }
}

function Get-JsonProp {
    param($Object, [string]$Name)
    if ($null -eq $Object) { return $null }
    $prop = $Object.PSObject.Properties[$Name]
    if ($null -ne $prop) { return $prop.Value }
    return $null
}

# Invoke-Api never throws on HTTP errors: it returns status + body so a step can
# decide (404 = skip, 4xx/5xx = failure with the body printed).
function Invoke-Api {
    param(
        [string]$Method,
        [string]$Path,
        $JsonBody,
        [string]$FormBody,
        [int]$MaxRedirection = 10
    )
    $headers = @{}
    if (-not [string]::IsNullOrEmpty($script:Csrf)) {
        $headers['X-CSRF-Token'] = $script:Csrf
    }
    $params = @{
        Uri                = ($script:BaseUrl + $Path)
        Method             = $Method
        WebSession         = $script:Session
        UseBasicParsing    = $true
        TimeoutSec         = 30
        MaximumRedirection = $MaxRedirection
        Headers            = $headers
        ErrorAction        = 'Stop'
    }
    if ($null -ne $JsonBody) {
        $params['ContentType'] = 'application/json; charset=utf-8'
        $params['Body'] = [System.Text.Encoding]::UTF8.GetBytes(($JsonBody | ConvertTo-Json -Depth 12 -Compress))
    }
    elseif (-not [string]::IsNullOrEmpty($FormBody)) {
        $params['ContentType'] = 'application/x-www-form-urlencoded; charset=utf-8'
        $params['Body'] = [System.Text.Encoding]::UTF8.GetBytes($FormBody)
    }

    try {
        $resp = Invoke-WebRequest @params
        $text = [string]$resp.Content
        return [pscustomobject]@{ Status = [int]$resp.StatusCode; Text = $text; Json = (ConvertFrom-JsonSafe $text); Ok = $true }
    }
    catch {
        $ex = $_.Exception
        $status = 0
        $text = ''
        $httpResp = $null
        # PowerShell 5.1 consumes the error response stream before throwing, so
        # the body lives in ErrorDetails.Message; PS7 exposes it as usual.
        if ($null -ne $_.ErrorDetails -and -not [string]::IsNullOrEmpty([string]$_.ErrorDetails.Message)) {
            $text = [string]$_.ErrorDetails.Message
        }
        foreach ($name in @('Response', 'HttpResponse')) {
            if ($ex.PSObject.Properties[$name]) {
                $candidate = $ex.$name
                if ($null -ne $candidate) { $httpResp = $candidate; break }
            }
        }
        if ($null -ne $httpResp) {
            try { $status = [int]$httpResp.StatusCode }
            catch {
                try { $status = [int]$httpResp.StatusCode.value__ } catch { $status = 0 }
            }
            try {
                $content = $httpResp.Content
                if ($null -ne $content -and $null -ne $content.PSObject.Methods['ReadAsStringAsync']) {
                    $text = [string]$content.ReadAsStringAsync().GetAwaiter().GetResult()
                }
                else {
                    $stream = $httpResp.GetResponseStream()
                    if ($null -ne $stream) {
                        $reader = New-Object System.IO.StreamReader($stream)
                        $text = $reader.ReadToEnd()
                        $reader.Dispose()
                    }
                }
            }
            catch {
                try { $text = [string]$httpResp.Content } catch { $text = '' }
            }
        }
        return [pscustomobject]@{ Status = $status; Text = $text; Json = (ConvertFrom-JsonSafe $text); Ok = $false }
    }
}

function Assert-Status {
    param($Response, [int[]]$Expected, [string]$What)
    if ($Expected -notcontains [int]$Response.Status) {
        Fail-Step ('{0}: unexpected HTTP {1} (expected {2})' -f $What, $Response.Status, ($Expected -join ' or ')) $Response
    }
}

function New-FormBody {
    param([hashtable]$Fields)
    $pairs = foreach ($key in $Fields.Keys) {
        '{0}={1}' -f [uri]::EscapeDataString([string]$key), [uri]::EscapeDataString([string]$Fields[$key])
    }
    return ($pairs -join '&')
}

# ------------------------------------------------------------ environment ---

function Get-FreePort {
    $listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
    $listener.Start()
    try { return ([System.Net.IPEndPoint]$listener.LocalEndpoint).Port }
    finally { $listener.Stop() }
}

function Resolve-GoExe {
    $candidates = New-Object System.Collections.ArrayList
    if ($env:KERNPAD_GO) { [void]$candidates.Add($env:KERNPAD_GO) }
    [void]$candidates.Add((Join-Path $script:RepoRoot '.toolchain\go\bin\go.exe'))
    [void]$candidates.Add((Join-Path (Split-Path -Parent $script:RepoRoot) 'kernpad-toolchain\go\bin\go.exe'))
    if ($env:GOROOT) { [void]$candidates.Add((Join-Path $env:GOROOT 'bin\go.exe')) }
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) { [void]$candidates.Add($cmd.Source) }
    [void]$candidates.Add('D:\software\go\bin\go.exe')
    foreach ($candidate in $candidates) {
        if ($candidate -and (Test-Path -LiteralPath $candidate -PathType Leaf)) { return $candidate }
    }
    return $null
}

function Build-Kernpad {
    param([string]$OutputPath)
    $go = Resolve-GoExe
    if (-not $go) {
        throw "kernpad.exe is missing and no Go toolchain was found. Install Go or pass -KernpadExe."
    }
    $goRoot = Split-Path -Parent (Split-Path -Parent $go)
    $toolRoot = Split-Path -Parent $goRoot
    $saved = @{}
    $overrides = @{
        GOROOT       = $goRoot
        GOPATH       = (Join-Path $toolRoot 'gopath')
        GOCACHE      = (Join-Path $toolRoot 'gocache')
        GOTMPDIR     = (Join-Path $toolRoot 'tmp')
        GOTOOLCHAIN  = 'local'
        CGO_ENABLED  = '0'
        TMP          = (Join-Path $toolRoot 'tmp')
        TEMP         = (Join-Path $toolRoot 'tmp')
    }
    foreach ($key in $overrides.Keys) {
        $saved[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $overrides[$key], 'Process')
        New-Item -ItemType Directory -Force -Path $overrides[$key] | Out-Null
    }
    Write-Log ("building kernpad.exe with {0}" -f $go) 'STEP'
    Push-Location $script:RepoRoot
    try {
        & $go build -o $OutputPath ./cmd/kernpad 2>&1 | ForEach-Object { Write-Log ([string]$_) 'INFO' }
        if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
    }
    finally {
        Pop-Location
        foreach ($key in $saved.Keys) {
            [Environment]::SetEnvironmentVariable($key, $saved[$key], 'Process')
        }
    }
}

function Wait-ForHealth {
    param([int]$TimeoutSec = 30)
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        if ($null -ne $script:Server -and $script:Server.HasExited) { return $false }
        try {
            $resp = Invoke-WebRequest -Uri ($script:BaseUrl + '/healthz') -UseBasicParsing -TimeoutSec 2
            if ([int]$resp.StatusCode -eq 200) { return $true }
        }
        catch { }
        Start-Sleep -Milliseconds 300
    }
    return $false
}

function Start-KernpadServer {
    $port = if ($Port -gt 0) { $Port } else { Get-FreePort }
    $script:BaseUrl = 'http://127.0.0.1:{0}' -f $port

    $tempBase = Join-Path $script:RepoRoot 'tmp'
    New-Item -ItemType Directory -Force -Path $tempBase | Out-Null
    $script:TempRoot = Join-Path $tempBase ('e2e-{0}-{1}' -f (Get-Date -Format 'yyyyMMdd-HHmmss'), (Get-Random -Minimum 1000 -Maximum 9999))
    $dataDir = Join-Path $script:TempRoot 'data'
    New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
    $script:ConfigPath = Join-Path $script:TempRoot 'kernpad.toml'
    $serverOut = Join-Path $script:TempRoot 'server.stdout.log'
    $serverErr = Join-Path $script:TempRoot 'server.stderr.log'
    $secret = [guid]::NewGuid().ToString('N')

    $config = @(
        'addr = "{0}"' -f $script:BaseUrl.Replace('http://', '')
        'base_url = "{0}"' -f $script:BaseUrl
        'data_dir = "{0}"' -f $dataDir
        'db_path = "{0}"' -f (Join-Path $dataDir 'kernpad.db')
        'media_dir = "{0}"' -f (Join-Path $dataDir 'media')
        'backup_dir = "{0}"' -f (Join-Path $dataDir 'backups')
        'plugin_dir = "{0}"' -f (Join-Path $dataDir 'plugins')
        'theme_dir = "{0}"' -f (Join-Path $script:RepoRoot 'themes')
        'env = "development"'
        'secret = "{0}"' -f $secret
        'cookie_secure = false'
        'log_level = "info"'
        'log_file = "{0}"' -f (Join-Path $dataDir 'logs\kernpad.log')
    )
    # UTF-8 without BOM: the tiny TOML parser must not see a BOM on the first key.
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($script:ConfigPath, ($config -join "`r`n"), $utf8NoBom)

    # Environment variables win over the config file, so pin every KERNPAD_*
    # value to this temp instance; a machine-wide setting must not leak a test
    # run into the developer's real data directory.
    $envOverrides = @{
        KERNPAD_ADDR        = $script:BaseUrl.Replace('http://', '')
        KERNPAD_BASE_URL    = $script:BaseUrl
        KERNPAD_DATA_DIR    = $dataDir
        KERNPAD_DB          = (Join-Path $dataDir 'kernpad.db')
        KERNPAD_MEDIA_DIR   = (Join-Path $dataDir 'media')
        KERNPAD_BACKUP_DIR  = (Join-Path $dataDir 'backups')
        KERNPAD_PLUGIN_DIR  = (Join-Path $dataDir 'plugins')
        KERNPAD_THEME_DIR   = (Join-Path $script:RepoRoot 'themes')
        KERNPAD_ENV         = 'development'
        KERNPAD_SECRET      = $secret
        KERNPAD_COOKIE_SECURE = '0'
        KERNPAD_LOG_LEVEL   = 'info'
        KERNPAD_LOG_FILE    = (Join-Path $dataDir 'logs\kernpad.log')
    }
    $savedEnv = @{}
    foreach ($key in $envOverrides.Keys) {
        $savedEnv[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $envOverrides[$key], 'Process')
    }

    Write-Log ("starting {0} on {1} (data: {2})" -f $script:ExePath, $script:BaseUrl, $dataDir) 'STEP'
    try {
        $argLine = '-config "{0}"' -f $script:ConfigPath
        $script:Server = Start-Process -FilePath $script:ExePath -ArgumentList $argLine `
            -WorkingDirectory $script:RepoRoot -PassThru -WindowStyle Hidden `
            -RedirectStandardOutput $serverOut -RedirectStandardError $serverErr
    }
    finally {
        foreach ($key in $savedEnv.Keys) {
            [Environment]::SetEnvironmentVariable($key, $savedEnv[$key], 'Process')
        }
    }

    if (-not (Wait-ForHealth -TimeoutSec 30)) {
        $detail = ''
        foreach ($file in @($serverErr, $serverOut)) {
            if (Test-Path -LiteralPath $file) {
                $detail += ("`n--- {0} ---`n" -f $file) + (Get-Content -LiteralPath $file -Raw -ErrorAction SilentlyContinue)
            }
        }
        if ($null -ne $script:Server) {
            try { $script:Server.HasExited | Out-Null } catch { }
        }
        throw ("server did not become healthy at {0}/healthz within 30s{1}" -f $script:BaseUrl, $detail)
    }
    Write-Log ("server healthy at {0}/healthz" -f $script:BaseUrl) 'PASS'
    Add-Result 'server.start' 'PASS' $script:BaseUrl
}

function Stop-KernpadServer {
    if ($null -eq $script:Server) { return }
    try {
        if (-not $script:Server.HasExited) {
            Write-Log ("stopping temp server (pid {0})" -f $script:Server.Id) 'INFO'
            Stop-Process -Id $script:Server.Id -Force -ErrorAction SilentlyContinue
        }
        $script:Server.WaitForExit(5000) | Out-Null
    }
    catch {
        Write-Log ("stop server: {0}" -f $_.Exception.Message) 'WARN'
    }
    finally {
        $script:Server = $null
    }
}

function Save-ServerLogs {
    if ([string]::IsNullOrEmpty($script:TempRoot)) { return }
    $files = @(
        (Join-Path $script:TempRoot 'server.stderr.log'),
        (Join-Path $script:TempRoot 'server.stdout.log'),
        (Join-Path $script:TempRoot 'data\logs\kernpad.log')
    )
    foreach ($file in $files) {
        if (Test-Path -LiteralPath $file) {
            Add-Content -LiteralPath $script:LogFile -Value ("`r`n===== {0} =====" -f $file) -Encoding UTF8
            try {
                Get-Content -LiteralPath $file -Raw | Add-Content -LiteralPath $script:LogFile -Encoding UTF8
            }
            catch {
                Add-Content -LiteralPath $script:LogFile -Value ("(could not read: {0})" -f $_.Exception.Message) -Encoding UTF8
            }
        }
    }
}

function Remove-TempData {
    if ([string]::IsNullOrEmpty($script:TempRoot)) { return }
    if ($KeepTemp) {
        Write-Log ("keeping temp data at {0}" -f $script:TempRoot) 'WARN'
        return
    }
    for ($i = 1; $i -le 5; $i++) {
        try {
            Remove-Item -LiteralPath $script:TempRoot -Recurse -Force -ErrorAction Stop
            return
        }
        catch {
            Start-Sleep -Milliseconds 400
        }
    }
    Write-Log ("could not remove temp directory {0}: {1}" -f $script:TempRoot, $_.Exception.Message) 'WARN'
}

# ------------------------------------------------------------------ steps ---

function Test-Install {
    # Backend contract (decodeJSON uses DisallowUnknownFields): username/email/
    # password are the JSON names for admin_username/admin_email/admin_password.
    $body = @{
        site_title = 'E2E'
        username   = 'e2e_admin'
        email      = 'e2e@example.com'
        password   = 'E2ePass!2345'
        sample     = $false
    }
    $resp = Invoke-Api -Method POST -Path '/api/v1/install' -JsonBody $body
    Assert-Status $resp @(200, 201) 'install'
    if ($resp.Json -and -not (Get-JsonProp $resp.Json 'installed')) {
        Fail-Step 'install: response did not report installed=true' $resp
    }
    Write-Log 'install: site created (E2E / e2e_admin)' 'PASS'
}

function Test-Login {
    $body = @{
        username = 'e2e_admin'
        password = 'E2ePass!2345'
    }
    $resp = Invoke-Api -Method POST -Path '/api/v1/auth/login' -JsonBody $body
    Assert-Status $resp @(200) 'login'
    $script:Csrf = [string](Get-JsonProp $resp.Json 'csrf')
    if ([string]::IsNullOrEmpty($script:Csrf)) {
        Fail-Step 'login: response has no csrf token' $resp
    }
    $me = Invoke-Api -Method GET -Path '/api/v1/me'
    Assert-Status $me @(200) 'login (/api/v1/me)'
    $user = Get-JsonProp $me.Json 'user'
    $name = [string](Get-JsonProp $user 'username')
    if ($name -ne 'e2e_admin') {
        Fail-Step ("login: session does not identify e2e_admin (got '{0}')" -f $name) $me
    }
    Write-Log 'login: session + csrf established' 'PASS'
}

function Test-CreatePost {
    $script:PostTitle = 'E2E 端到端测试文章'
    $body = @'
# E2E 端到端测试

这是一段用于端到端测试的中文正文，用来确认 Markdown 渲染、中文编码与发布流程都正常。

- 第一条列表项
- 第二条列表项

> 引用块：如果你看到这段文字，说明整条链路是通的。
'@
    $payload = @{
        type        = 'post'
        title       = $script:PostTitle
        slug        = 'e2e-post'
        content_raw = $body
        excerpt     = 'E2E 端到端测试摘要'
        status      = 'published'
    }
    $resp = Invoke-Api -Method POST -Path '/api/v1/content' -JsonBody $payload
    Assert-Status $resp @(201) 'content.create'
    $script:ContentId = [string](Get-JsonProp $resp.Json 'id')
    $status = [string](Get-JsonProp $resp.Json 'status')
    if ([string]::IsNullOrEmpty($script:ContentId)) {
        Fail-Step 'content.create: response has no id' $resp
    }
    if ($status -ne 'published') {
        Fail-Step ("content.create: expected status published, got '{0}'" -f $status) $resp
    }
    Write-Log ("content.create: published id={0} slug=e2e-post" -f $script:ContentId) 'PASS'
}

function Test-PublicPost {
    $resp = Invoke-Api -Method GET -Path '/posts/e2e-post'
    Assert-Status $resp @(200) 'public post'
    if (-not $resp.Text.Contains($script:PostTitle)) {
        Fail-Step ("public post: body does not contain the article title '{0}'" -f $script:PostTitle) $resp
    }
    if (-not $resp.Text.Contains('端到端测试')) {
        Fail-Step 'public post: body does not contain the Chinese article content' $resp
    }
    Write-Log 'public post: 200 and title rendered' 'PASS'
}

function Test-Comment {
    Write-Log 'comments: creating a pending comment' 'STEP'
    $captcha = Invoke-Api -Method GET -Path '/api/v1/comments/captcha'
    if ($captcha.Status -eq 404) {
        Write-Log 'comments.captcha: 404 - endpoint not implemented, skipped' 'SKIP'
        Add-Result 'comments.captcha' 'SKIP' 'GET /api/v1/comments/captcha -> 404'
    }
    elseif ($captcha.Status -eq 200) {
        $script:CaptchaId = [string](Get-JsonProp $captcha.Json 'id')
        $question = [string](Get-JsonProp $captcha.Json 'question')
        $script:CaptchaAnswer = ''
        if ($question -match '(\d+)\s*([+\-−–x*×])\s*(\d+)') {
            $a = [int]$Matches[1]; $b = [int]$Matches[3]
            switch ($Matches[2]) {
                '+' { $script:CaptchaAnswer = [string]($a + $b) }
                '-' { $script:CaptchaAnswer = [string]($a - $b) }
                '−' { $script:CaptchaAnswer = [string]($a - $b) }
                '–' { $script:CaptchaAnswer = [string]($a - $b) }
                default { $script:CaptchaAnswer = [string]($a * $b) }
            }
        }
        Write-Log ("comments.captcha: challenge issued ({0}, answer {1})" -f $question, $script:CaptchaAnswer) 'PASS'
        Add-Result 'comments.captcha' 'PASS' 'challenge issued'
    }
    else {
        Fail-Step ("comments.captcha: unexpected HTTP {0}" -f $captcha.Status) $captcha
    }

    $marker = 'e2e-comment-{0}' -f (Get-Date -Format 'HHmmss')
    $commentText = "这是一条 E2E 自动评论 $marker"
    $payload = @{
        content_id = $script:ContentId
        post_slug  = 'e2e-post'
        slug       = 'e2e-post'
        author     = 'E2E Bot'
        email      = 'e2e-bot@example.com'
        body       = $commentText
        content    = $commentText
    }
    $resp = Invoke-Api -Method POST -Path '/api/v1/comments' -JsonBody $payload
    $via = 'POST /api/v1/comments'
    if ($resp.Status -eq 404 -or $resp.Status -eq 405) {
        Write-Log ("comments.create: {0} -> {1}, falling back to POST /comment" -f $via, $resp.Status) 'WARN'
        $form = New-FormBody @{
            content_id = $script:ContentId
            author     = 'E2E Bot'
            email      = 'e2e-bot@example.com'
            body       = $commentText
            website    = ''
            captcha_id = $(if ($script:CaptchaId) { $script:CaptchaId } else { '' })
            captcha    = $(if ($script:CaptchaAnswer) { $script:CaptchaAnswer } else { '' })
        }
        $resp = Invoke-Api -Method POST -Path '/comment' -FormBody $form
        $via = 'POST /comment (form fallback)'
        Assert-Status $resp @(200, 201, 303) 'comments.create (form fallback)'
    }
    else {
        Assert-Status $resp @(201) 'comments.create'
        $status = [string](Get-JsonProp $resp.Json 'status')
        if ($status -ne 'pending') {
            Fail-Step ("comments.create: expected status pending, got '{0}'" -f $status) $resp
        }
    }

    # Verify through the moderation API that the comment really is pending.
    $list = Invoke-Api -Method GET -Path '/api/v1/comments?status=pending&page=1&page_size=50'
    Assert-Status $list @(200) 'comments.list'
    $items = @(Get-JsonProp $list.Json 'items')
    $found = $items | Where-Object { ([string]$_.body).Contains($marker) } | Select-Object -First 1
    if ($null -eq $found) {
        Fail-Step ("comments.list: pending comment containing '{0}' not found" -f $marker) $list
    }
    if ([string]$found.status -ne 'pending') {
        Fail-Step ("comments.list: comment status is '{0}', expected pending" -f $found.status) $list
    }
    Write-Log ("comments.create: {0} -> pending comment id={1}" -f $via, $found.id) 'PASS'
    Add-Result 'comments.create' 'PASS' "$via -> pending"
}

function Test-Backups {
    # 1. list
    $list = Invoke-Api -Method GET -Path '/api/v1/ops/backups'
    Assert-Status $list @(200) 'backups.list'
    Write-Log 'backups.list: 200' 'PASS'

    # 2. create (plural route per contract, singular is what the backend ships)
    $create = Invoke-Api -Method POST -Path '/api/v1/ops/backups'
    $endpoint = 'POST /api/v1/ops/backups'
    if ($create.Status -eq 404 -or $create.Status -eq 405) {
        Write-Log ("backups.create: {0} -> {1}, trying POST /api/v1/ops/backup" -f $endpoint, $create.Status) 'WARN'
        $create = Invoke-Api -Method POST -Path '/api/v1/ops/backup'
        $endpoint = 'POST /api/v1/ops/backup'
    }
    Assert-Status $create @(200, 201) 'backups.create'
    $file = [string](Get-JsonProp $create.Json 'file')
    if ([string]::IsNullOrEmpty($file)) {
        Fail-Step 'backups.create: response has no file name' $create
    }
    Write-Log ("backups.create: {0} -> {1}" -f $endpoint, $file) 'PASS'
    Add-Result 'backups.create' 'PASS' "$endpoint -> $file"

    # 3. list again and require the new file to show up
    $list2 = Invoke-Api -Method GET -Path '/api/v1/ops/backups'
    Assert-Status $list2 @(200) 'backups.list (after create)'
    $items = @(Get-JsonProp $list2.Json 'items')
    $hit = $items | Where-Object { [string]$_.file -eq $file } | Select-Object -First 1
    if ($null -eq $hit) {
        Fail-Step ("backups.list: created backup '{0}' is not listed" -f $file) $list2
    }
    Write-Log ("backups.list: {0} item(s), includes {1}" -f $items.Count, $file) 'PASS'
    Add-Result 'backups.list' 'PASS' "$($items.Count) item(s)"

    # 4. poll /ops/jobs until done (or 30s); the shipped backup endpoint is
    #    synchronous, so "no job at all" is a skip, not a failure.
    $deadline = (Get-Date).AddSeconds(30)
    $seenJob = $null
    $done = $false
    $emptyPolls = 0
    while ((Get-Date) -lt $deadline) {
        $jobs = Invoke-Api -Method GET -Path '/api/v1/ops/jobs'
        Assert-Status $jobs @(200) 'jobs.list'
        $jobItems = @(Get-JsonProp $jobs.Json 'items')
        $job = $jobItems | Where-Object {
            [string]$_.kind -eq 'backup.create' -or [string]$_.type -eq 'backup'
        } | Sort-Object { [string]$_.created_at } -Descending | Select-Object -First 1
        if ($null -ne $job) {
            $seenJob = $job
            if ([string]$job.status -eq 'done') { $done = $true; break }
            if ([string]$job.status -eq 'failed') {
                Fail-Step ("jobs.list: backup job failed: {0}" -f $job.last_error) $jobs
            }
            if ([string]$job.status -eq 'running' -or [string]$job.status -eq 'pending') {
                $emptyPolls = 0
            }
        }
        else {
            $emptyPolls++
            if ($emptyPolls -ge 3) { break }
        }
        Start-Sleep -Milliseconds 1000
    }
    if ($done) {
        Write-Log ("jobs: backup.create job {0} finished" -f $seenJob.id) 'PASS'
        Add-Result 'backups.job' 'PASS' 'backup.create -> done'
    }
    elseif ($null -eq $seenJob) {
        Write-Log 'jobs: no backup job appeared (backup endpoint is synchronous) - skipped' 'SKIP'
        Add-Result 'backups.job' 'SKIP' 'no backup.create job (synchronous backup)'
    }
    else {
        Fail-Step ("jobs: backup.create job {0} not done within 30s (status {1})" -f $seenJob.id, $seenJob.status) $null
    }

    # 5. preview (documented endpoint; not implemented yet -> skip on 404)
    $preview = Invoke-Api -Method GET -Path ('/api/v1/ops/backups/preview?file=' + [uri]::EscapeDataString($file))
    if ($preview.Status -eq 404) {
        Write-Log 'backups.preview: 404 - endpoint not implemented, skipped' 'SKIP'
        Add-Result 'backups.preview' 'SKIP' 'GET /api/v1/ops/backups/preview -> 404'
        return
    }
    Assert-Status $preview @(200) 'backups.preview'
    $tables = Get-JsonProp $preview.Json 'tables'
    $previewType = [string](Get-JsonProp $preview.Json 'type')
    $tableCount = 0
    if ($null -eq $tables) { $tableCount = 0 }
    elseif ($tables -is [string]) { $tableCount = $tables.Length }
    else { $tableCount = @($tables | Where-Object { $null -ne $_ }).Count }
    if ($tableCount -le 0) {
        # A SQLite backup is a raw .db copy: the preview handler deliberately
        # reports tables:[] (restore = restart + file swap). Accept that shape
        # only for the sqlite-file preview; anything else must list tables.
        if ($previewType -eq 'sqlite-file') {
            Write-Log 'backups.preview: 200, sqlite-file backup (tables empty by design)' 'PASS'
            Add-Result 'backups.preview' 'PASS' 'sqlite-file preview (no table listing)'
            return
        }
        Fail-Step 'backups.preview: tables is empty' $preview
    }
    Write-Log ("backups.preview: 200, {0} table(s)" -f $tableCount) 'PASS'
    Add-Result 'backups.preview' 'PASS' "$tableCount table(s)"
}

# ------------------------------------------------------------------- main ---

function Write-Summary {
    Write-Log '================ E2E summary ================' 'STEP'
    foreach ($item in $script:Results) {
        $detail = if ($item.Detail) { ' - ' + $item.Detail } else { '' }
        Write-Log ('{0,-6} {1}{2}' -f $item.Status, $item.Step, $detail) $(if ($item.Status -eq 'PASS') { 'PASS' } elseif ($item.Status -eq 'SKIP') { 'SKIP' } else { 'FAIL' })
    }
    $passed = @($script:Results | Where-Object { $_.Status -eq 'PASS' }).Count
    $skipped = @($script:Results | Where-Object { $_.Status -eq 'SKIP' }).Count
    $failed = @($script:Results | Where-Object { $_.Status -eq 'FAIL' }).Count
    $line = 'passed: {0}  skipped: {1}  failed: {2}' -f $passed, $skipped, $failed
    Write-Log $line $(if ($failed -gt 0) { 'FAIL' } else { 'PASS' })
    Write-Log ("log: {0}" -f $script:LogFile) 'INFO'
}

# Fresh log for this run.
Set-Content -LiteralPath $script:LogFile -Value ('Kernpad E2E run {0}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss')) -Encoding UTF8

try {
    Write-Log ("repo: {0}" -f $script:RepoRoot) 'INFO'
    $script:ExePath = if ($KernpadExe) { $KernpadExe } else { Join-Path $script:RepoRoot 'kernpad.exe' }
    if ($Rebuild -or -not (Test-Path -LiteralPath $script:ExePath -PathType Leaf)) {
        if ($KernpadExe -and -not $Rebuild -and -not (Test-Path -LiteralPath $script:ExePath)) {
            throw ("binary not found: {0}" -f $script:ExePath)
        }
        Build-Kernpad -OutputPath $script:ExePath
    }
    Write-Log ("binary: {0}" -f $script:ExePath) 'INFO'

    $script:Session = New-Object Microsoft.PowerShell.Commands.WebRequestSession
    Start-KernpadServer

    $script:CurrentStep = 'install'
    Test-Install
    Add-Result 'install' 'PASS' 'site E2E / e2e_admin'

    $script:CurrentStep = 'login'
    Test-Login
    Add-Result 'login' 'PASS' 'session + csrf'

    $script:CurrentStep = 'content.create'
    Test-CreatePost
    Add-Result 'content.create' 'PASS' 'e2e-post published'

    $script:CurrentStep = 'public.post'
    Test-PublicPost
    Add-Result 'public.post' 'PASS' '200 + title'

    $script:CurrentStep = 'comments'
    Test-Comment

    $script:CurrentStep = 'backups'
    Test-Backups

    Write-Summary
    exit 0
}
catch {
    $message = $_.Exception.Message
    Write-Log ("FAILED at [{0}]: {1}" -f $script:CurrentStep, $message) 'FAIL'
    if (-not [string]::IsNullOrEmpty($script:Failure)) {
        Write-Log '--- failing response body ---' 'FAIL'
        Add-Content -LiteralPath $script:LogFile -Value $script:Failure -Encoding UTF8
        Write-Host $script:Failure -ForegroundColor DarkRed
    }
    Add-Result $script:CurrentStep 'FAIL' $message
    Write-Summary
    exit 1
}
finally {
    Stop-KernpadServer
    Save-ServerLogs
    Remove-TempData
}
