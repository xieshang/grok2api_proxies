@echo off
docker build -t grok2api:local . > build-backend.log 2>&1
echo EXIT_CODE=%ERRORLEVEL% >> build-backend.log
