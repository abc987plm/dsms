@echo off
REM DSMS 客户端 Windows x86_64 编译脚本
REM 产出: dist\x86_64-pc-windows-msvc\{dsms_client.exe, dsms_worker.exe}
REM 用法: build.bat
setlocal EnableDelayedExpansion

set "ROOT=%~dp0..\.."
for %%I in ("%ROOT%") do set "ROOT=%%~fI"
set "DIST=%ROOT%\dist"
set "TARGET=x86_64-pc-windows-msvc"
set "EXE_EXT=.exe"

set "OUT=%DIST%\%TARGET%"
if not exist "%OUT%" mkdir "%OUT%"

REM ---------- 前置检查 ----------
echo [INFO] Checking Go...
where go >nul 2>&1 || ( echo [ERROR] Go not found, need Go 1.22+ & exit /b 1 )
where cargo >nul 2>&1 || ( echo [ERROR] Rust toolchain not found & exit /b 1 )

REM ---------- Rust daemon ----------
echo [INFO] Building dsms_client (target=%TARGET%, crt-static)...
pushd "%ROOT%\dsms_client"

set "RUSTFLAGS=-C target-feature=+crt-static"
cargo build --release --target "%TARGET%" || ( echo [ERROR] dsms_client build failed & popd & exit /b 1 )

set "BIN=target\%TARGET%\release\dsms_client%EXE_EXT%"
if exist "%BIN%" (
    copy /y "%BIN%" "%OUT%\dsms_client%EXE_EXT%" >nul
    echo [INFO] OK: %OUT%\dsms_client%EXE_EXT%
) else (
    echo [ERROR] dsms_client.exe not found after build
    popd & exit /b 1
)
popd

REM ---------- Go Worker ----------
echo [INFO] Building dsms_worker (windows/amd64)...
pushd "%ROOT%\dsms_worker"

set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-s -w" -o "%OUT%\dsms_worker%EXE_EXT%" .\cmd\dsms_worker || ( echo [ERROR] dsms_worker build failed & popd & exit /b 1 )

if exist "%OUT%\dsms_worker%EXE_EXT%" (
    echo [INFO] OK: %OUT%\dsms_worker%EXE_EXT%
) else (
    echo [ERROR] dsms_worker.exe not found after build
    popd & exit /b 1
)
popd

REM ---------- Copy deploy files ----------
copy /y "%ROOT%\deploy\windows\install.ps1" "%OUT%\install.ps1" >nul 2>&1
copy /y "%ROOT%\deploy\windows\install.bat" "%OUT%\install.bat" >nul 2>&1
copy /y "%ROOT%\deploy\windows\config.toml" "%OUT%\config.toml" >nul 2>&1

REM ---------- Package ----------
set "PKG=%DIST%\windows.zip"
if exist "%PKG%" del /q "%PKG%"
pushd "%DIST%"
powershell -Command "Compress-Archive -Path '%TARGET%\*' -DestinationPath '%PKG%'"
popd
echo [INFO] Package: %PKG%

echo Done.
endlocal
