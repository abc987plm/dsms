@echo off
rem DSMS Client Windows one-click installer
rem Layout (all files in the same folder as install.bat):
rem   install.bat  install.ps1  config.toml  dsms_client.exe  dsms_worker.exe
rem Usage: double-click to run (auto elevates via UAC).
rem NOTE: keep this file ASCII-only. cmd.exe parses .bat in the ANSI codepage;
rem Chinese text must live in install.ps1 (UTF-8 BOM), not here.

setlocal EnableExtensions

rem --- auto elevate to administrator ---
net session >nul 2>&1
if not "%errorlevel%"=="0" (
    echo [INFO] Requesting administrator privileges, please confirm the UAC prompt...
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b 1
)

rem --- required files live next to this script ---
set "SCRIPT_DIR=%~dp0"

if not exist "%SCRIPT_DIR%install.ps1" (
    echo [ERROR] install.ps1 not found, put it next to install.bat
    pause
    exit /b 1
)
if not exist "%SCRIPT_DIR%dsms_client.exe" (
    echo [ERROR] dsms_client.exe not found, put it next to install.bat
    pause
    exit /b 1
)
if not exist "%SCRIPT_DIR%dsms_worker.exe" (
    echo [ERROR] dsms_worker.exe not found, put it next to install.bat
    pause
    exit /b 1
)

rem --- config file: config.toml preferred, fallback config.toml.example ---
set "CONFIG_FILE="
if exist "%SCRIPT_DIR%config.toml" set "CONFIG_FILE=%SCRIPT_DIR%config.toml"
if not defined CONFIG_FILE (
    if exist "%SCRIPT_DIR%config.toml.example" set "CONFIG_FILE=%SCRIPT_DIR%config.toml.example"
)

rem --- run install.ps1: create dirs, copy files, register and start service ---
echo [INFO] Source dir: %SCRIPT_DIR%
if defined CONFIG_FILE (
    echo [INFO] Config: %CONFIG_FILE%
    powershell -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT_DIR%install.ps1" -Config "%CONFIG_FILE%" -SourceDir "%SCRIPT_DIR%"
) else (
    echo [WARN] config.toml not found, daemon built-in defaults will be used
    powershell -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT_DIR%install.ps1" -SourceDir "%SCRIPT_DIR%"
)
set "INSTALL_RC=%errorlevel%"

rem --- show service status ---
echo.
sc.exe query DSMS
echo.

if "%INSTALL_RC%"=="0" (
    echo [INFO] Install finished.
) else (
    echo [ERROR] Install failed, exit code: %INSTALL_RC%
)
if exist "C:\ProgramData\dsms\logs" (
    echo [INFO] Log files:
    dir /b /o-d "C:\ProgramData\dsms\logs"
)
pause
endlocal & exit /b %INSTALL_RC%
