# DSMS Client Windows 安装脚本
# 用法: powershell -ExecutionPolicy Bypass -File install.ps1 [-Config <path>] [-InstallDir <path>]
#
# 功能：
# 1. 创建目录结构
# 2. 拷贝二进制文件
# 3. 安装配置文件
# 4. 注册 Windows Service（dsms_client.exe --install）
# 5. 启动服务

param(
    [string]$Config = "",
    [string]$InstallDir = "C:\ProgramData\dsms",
    [string]$SourceDir = "."
)

# ─── 颜色输出 ───
function Write-Info  { Write-Host "[INFO]  $args" -ForegroundColor Green }
function Write-Warn  { Write-Host "[WARN]  $args" -ForegroundColor Yellow }
function Write-Error { Write-Host "[ERROR] $args" -ForegroundColor Red }

# ─── 管理员检查 ───
if (-NOT ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Error "请以管理员权限运行此脚本"
    exit 1
}

# 统一目录：二进制、配置、日志、pid 全部在 InstallDir 下分别放 bin/、config/、logs/、run/ 子目录
$BinDir    = "$InstallDir\bin"
$TasksDir  = "$InstallDir\tasks"
$RunDir    = "$InstallDir\run"
$LogsDir   = "$InstallDir\logs"
$ConfigDir = "$InstallDir\config"

# ─── 创建目录 ───
$dirs = @(
    "$InstallDir",
    "$BinDir",
    "$TasksDir",
    "$RunDir",
    "$LogsDir",
    "$ConfigDir"
)
foreach ($dir in $dirs) {
    if (-not (Test-Path $dir)) {
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
        Write-Info "创建目录: $dir"
    }
}

# ─── 拷贝二进制 ───
function Copy-Bin {
    param([string]$Src, [string]$Dst)
    if (-not (Test-Path $Src)) {
        # 尝试从常见子目录查找
        $altPaths = @(
            "$SourceDir\$Src",
            "$SourceDir\x86_64-pc-windows-msvc\$Src",
            "$SourceDir\windows-amd64\$Src",
            "$SourceDir\release\$Src"
        )
        $found = $false
        foreach ($alt in $altPaths) {
            if (Test-Path $alt) {
                $Src = $alt
                $found = $true
                break
            }
        }
        if (-not $found) {
            Write-Error "缺少二进制文件: $Src"
            Write-Error "请先编译: cargo build --release --target x86_64-pc-windows-msvc"
            exit 1
        }
    }
    Copy-Item -Path $Src -Destination $Dst -Force
    Write-Info "安装: $Dst"
}

Copy-Bin "dsms_client.exe" "$BinDir\dsms_client.exe"
Copy-Bin "dsms_worker.exe"  "$BinDir\dsms_worker.exe"

# ─── 配置 ───
$ConfigPath = "$ConfigDir\config"
if ($Config -and (Test-Path $Config)) {
    Copy-Item -Path $Config -Destination $ConfigPath -Force
    Write-Info "使用配置: $Config -> $ConfigPath"
} elseif (-not (Test-Path $ConfigPath)) {
    $defaultConfig = "$SourceDir\config.toml.example"
    if (Test-Path $defaultConfig) {
        Copy-Item -Path $defaultConfig -Destination $ConfigPath -Force
        Write-Info "使用默认配置: $ConfigPath (请按环境修改)"
    } else {
        Write-Warn "未找到 config.toml.example，将使用守护进程内置默认值"
    }
}

# ─── 防火墙规则（可选） ───
# Named Pipe 是本机通信，无需防火墙规则

# ─── 注册 Windows Service ───
Write-Info "注册 Windows Service 'DSMS'..."
$dsms_client = "$BinDir\dsms_client.exe"
if (-not (Test-Path $dsms_client)) {
    Write-Error "找不到 dsms_client.exe"
    exit 1
}

# 先卸载已有的服务（如果存在）
$existing = Get-Service -Name "DSMS" -ErrorAction SilentlyContinue
if ($existing) {
    Write-Info "停止已有服务..."
    Stop-Service -Name "DSMS" -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 2
    Write-Info "卸载已有服务..."
    & $dsms_client --uninstall 2>&1 | Out-Null
    Start-Sleep -Seconds 2
}

# 安装服务（守护进程内部用 --config 参数指向统一配置文件）
$result = & $dsms_client --install --config $ConfigPath 2>&1
Write-Info "安装结果: $result"

# ─── 启动服务 ───
Write-Info "启动 DSMS 服务..."
Start-Service -Name "DSMS" -ErrorAction SilentlyContinue
Start-Sleep -Seconds 3

$svc = Get-Service -Name "DSMS" -ErrorAction SilentlyContinue
if ($svc -and $svc.Status -eq "Running") {
    Write-Info "DSMS 服务已启动"
} else {
    Write-Warn "DSMS 服务启动失败，请检查事件日志: Get-EventLog -LogName Application -Source DSMS -Newest 20"
}

Write-Info "安装完成。"
Write-Info "目录结构:"
Write-Info "  $BinDir\dsms_client.exe   守护进程"
Write-Info "  $BinDir\dsms_worker.exe    Worker"
Write-Info "  $TasksDir\                任务二进制包"
Write-Info "  $RunDir\                  PID 文件"
Write-Info "  $LogsDir\                 日志"
Write-Info "  $ConfigPath               配置文件"
Write-Info ""
Write-Info "管理命令:"
Write-Info "  sc.exe start DSMS    启动服务"
Write-Info "  sc.exe stop DSMS     停止服务"
Write-Info "  sc.exe query DSMS    查询状态"
Write-Info "  $dsms_client --uninstall  卸载服务"
