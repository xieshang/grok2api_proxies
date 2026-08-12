@echo off
setlocal
echo Building grok2api backend...

set "LOG=build-backend.log"
set "MAX_BYTES=104857600"
if exist "%LOG%" del /f /q "%LOG%" >nul 2>&1

docker build --progress=plain -t grok2api:local . > "%LOG%" 2>&1
set "BUILD_EXIT=%ERRORLEVEL%"

powershell -NoProfile -Command ^
  "$p='%CD%\%LOG%'; if (Test-Path -LiteralPath $p) { $len=(Get-Item -LiteralPath $p).Length; if ($len -gt %MAX_BYTES%) { $fs=[IO.File]::Open($p,'Open','ReadWrite'); try { $fs.SetLength(%MAX_BYTES%) } finally { $fs.Close() }; Add-Content -LiteralPath $p -Value \"`n[log truncated to 100MB]`n\" -Encoding utf8 } }"

echo EXIT_CODE=%BUILD_EXIT%>> "%LOG%"
if %BUILD_EXIT% equ 0 (
  echo Build succeeded.
  exit /b 0
) else (
  echo Build failed. Check build-backend.log
  exit /b %BUILD_EXIT%
)
