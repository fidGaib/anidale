@echo off
title AniDale: server setup
setlocal

rem Папка скрипта -> корень проекта (рядом лежат server-go, media, search и client)
cd /d "%~dp0.." || exit /b 1

set /p env=Create server-go\.env with random secrets? y/n:
if /i "%env%"=="y" (
    powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0new-env.ps1"
)

echo Building Go server...
pushd server-go && go build -o bin\anidale.exe .\cmd\anidale && popd || exit /b 1

set /p rust=Build Rust services media and search (first build takes a few minutes)? y/n:
if /i "%rust%"=="y" (
    pushd media && cargo build --release && popd
    pushd search && cargo build --release && popd
)

echo Done. Migrations are applied when the server starts: server-go\bin\anidale.exe
