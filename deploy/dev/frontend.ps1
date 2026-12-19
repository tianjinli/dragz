#Requires -Version 5.1
<#
.SYNOPSIS
    (Re)start the local admin-ui Vite dev server on Windows.

.DESCRIPTION
    Windows counterpart of deploy/dev/frontend.sh. The frontend hot-reloads on
    source changes, so this is only needed when the server is not running, after
    a vite.config / dependency change, or when the proxy target moves.

    Flow: stop any running admin-ui -> assert port free -> start vite -> health check.

.PARAMETER ApiTarget
    Optional backend origin the dev proxy forwards /api to (VITE_API_TARGET).
    When omitted, vite.config.ts decides.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File deploy\dev\frontend.ps1
    powershell -ExecutionPolicy Bypass -File deploy\dev\frontend.ps1 -ApiTarget http://127.0.0.1:5280
#>
[CmdletBinding()]
param(
    [string]$ApiTarget
)

$ErrorActionPreference = 'Stop'

$Root      = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$WebDir    = Join-Path $Root 'frontend\admin'
$Runlogs   = Join-Path $Root '.runlogs'
$UiVite    = Join-Path $WebDir 'node_modules\vite\bin\vite.js'
$UiConfig  = Join-Path $WebDir 'vite.config.ts'
$PidFile   = Join-Path $Runlogs 'admin-ui.pid'
$LogFile   = Join-Path $Runlogs 'admin-ui.host.log'
$Port      = 5279

function Log($m) { Write-Host ("==> {0}" -f $m) -ForegroundColor Cyan }
function Ok($m)  { Write-Host ("  ok {0}"  -f $m) -ForegroundColor Green }
function Die($m) { Write-Host ("  xx {0}"  -f $m) -ForegroundColor Red; exit 1 }

# node.exe processes whose command line references this project's vite entry or config.
function Get-AdminUiPids {
    $pats = @([regex]::Escape($UiVite), [regex]::Escape($UiConfig))
    $relativeVite = 'node_modules[\\/]vite[\\/]bin[\\/]vite\.js'
    $portArg = "--port(?:=|\s+)$Port(?:\s|$)"
    Get-CimInstance Win32_Process -Filter "Name = 'node.exe'" -ErrorAction SilentlyContinue |
        Where-Object {
            $cl = $_.CommandLine
            if (-not $cl) { return $false }
            ($cl -match ($pats -join '|')) -or
                (($cl -match $relativeVite) -and ($cl -match $portArg))
        } |
        Select-Object -ExpandProperty ProcessId
}

function Stop-AdminUi {
    $pids = @(Get-AdminUiPids)
    if ($pids.Count -eq 0) {
        if (Test-Path $PidFile) { Remove-Item -Force $PidFile }
        Log 'no running admin-ui process'
        return
    }
    Log 'stopping admin-ui'
    foreach ($procId in $pids) {
        Stop-Process -Id $procId -Force -ErrorAction SilentlyContinue
    }
    $deadline = (Get-Date).AddSeconds(10)
    while ((Get-Date) -lt $deadline) {
        $alive = @(Get-AdminUiPids)
        if ($alive.Count -eq 0) { break }
        Start-Sleep -Milliseconds 500
    }
    if (Test-Path $PidFile) { Remove-Item -Force $PidFile }
    Ok ("admin-ui stopped ({0} process(es))" -f $pids.Count)
}

function Assert-PortFree {
    $owners = @(
        (Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue |
            Select-Object -ExpandProperty OwningProcess -Unique)
    )
    if ($owners.Count -gt 0) {
        Die ("port {0} is still occupied by PID(s): {1}" -f $Port, ($owners -join ', '))
    }
}

function Start-AdminUi {
    $node = Get-Command node -ErrorAction SilentlyContinue
    if (-not $node) {
        Die 'node not found in PATH — install Node.js (LTS) and retry'
    }
    if (-not (Test-Path $UiVite)) {
        Die ("frontend dependencies missing: {0}" -f $UiVite)
    }
    New-Item -ItemType Directory -Force -Path $Runlogs | Out-Null

    if ($ApiTarget) { $env:VITE_API_TARGET = $ApiTarget }

    Log ("starting admin-ui (log: {0})" -f $LogFile)
    $proc = Start-Process -FilePath $node.Source `
        -ArgumentList @($UiVite, '--config', $UiConfig, '--port', $Port, '--strictPort') `
        -WorkingDirectory $WebDir `
        -WindowStyle Hidden `
        -RedirectStandardOutput $LogFile `
        -RedirectStandardError "$Runlogs\admin-ui.host.err.log" `
        -PassThru
    Set-Content -Path $PidFile -Value $proc.Id
}

function Wait-Http($url, $limit, $label) {
    Write-Host ("    waiting for {0} " -f $label) -NoNewline
    $waited = 0
    while ($waited -lt $limit) {
        try {
            $resp = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 3 -Proxy $null
            if ([int]$resp.StatusCode -ge 200 -and [int]$resp.StatusCode -lt 300) {
                Write-Host (" ready (HTTP {0})" -f $resp.StatusCode) -ForegroundColor Green
                return $true
            }
        } catch { }
        Write-Host '.' -NoNewline
        Start-Sleep -Seconds 2
        $waited += 2
    }
    Write-Host ' timeout' -ForegroundColor Red
    return $false
}

Stop-AdminUi
Assert-PortFree
Start-AdminUi
if (-not (Wait-Http "http://127.0.0.1:$Port/" 90 'admin-ui')) {
    Die ("admin-ui failed; check {0}" -f $LogFile)
}
Ok 'admin-ui restarted'
