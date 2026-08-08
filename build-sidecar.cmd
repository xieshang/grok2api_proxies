@echo off
cd /d G:\XSC\Docker\stacks\grok2api
docker compose --profile quality-guard build egress-quality-guard > G:\XSC\Docker\stacks\grok2api\sidecar-build.log 2>&1
echo EXIT:%ERRORLEVEL% >> G:\XSC\Docker\stacks\grok2api\sidecar-build.log

